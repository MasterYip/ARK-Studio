/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.widget.*;

import androidx.appcompat.app.AlertDialog;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.*;

import org.json.*;



/** Project search, the account-wide message board, device resources and document export. */
public final class WorkspaceToolsActivity extends BaseActivity {
    private String route, format, query = "";
    private String include = "", exclude = "";
    private boolean matchCase, wholeWord, regex, unread;
    private int generation;
    private static final int SAVE_BUNDLE = 72;
    private String filterKind = "";
    private JSONObject board;
    private ForceSurface resourceSurface;
    private GraphLoadingView resourceLoadingView;
    private JSONObject resourceInventory;
    private long resourceSeq;
    private static final java.util.concurrent.ConcurrentHashMap<String, String> PREFERRED_RESOURCE_PATH =
            new java.util.concurrent.ConcurrentHashMap<>();
    private static final String RESOURCES = "#/execute/resources";
    private static final String[] EXECUTE_ROUTES = {
        WebRoutes.RUNS, WebRoutes.BOARD, WebRoutes.GPU, RESOURCES, WebRoutes.EDITOR
    };


    static Intent intent(Context c, String route) {
        return new Intent(c, WorkspaceToolsActivity.class).putExtra("route", route);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        route = getIntent().getStringExtra("route");
        if (state != null) {
            query = state.getString("query", "");
            include = state.getString("include", "");
            exclude = state.getString("exclude", "");
            format = state.getString("format");
            matchCase = state.getBoolean("case");
            wholeWord = state.getBoolean("word");
            regex = state.getBoolean("regex");
            unread = state.getBoolean("unread");
            filterKind = state.getString("kind", "");
        }
        int label =
                "#/search".equals(route)
                        ? R.string.global_search
                        : "#/export/bundle".equals(route)
                                ? R.string.graph_export_bundle
                                : "#/export".equals(route)
                                        ? R.string.menu_export
                                        : "#/myboard".equals(route)
                                                ? R.string.shell_my_board
                                                : R.string.shell_resources;
        if (RESOURCES.equals(route)) {
            buildWorkspaceFrame(getString(label), MobileWorkspaceBar.Workspace.EXECUTE);
            setWorkspaceTabs(new int[]{R.string.nav_runs, R.string.nav_tasks, R.string.nav_gpu,
                    R.string.shell_resources, R.string.web_editor}, 3, index -> {
                if (index != 3) WorkspaceMenu.open(this, EXECUTE_ROUTES[index]);
            });
        } else buildFrame(getString(label), true);
        setSubtitle(session.projectName);
        reload();
        if (state == null && "#/export/bundle".equals(route)) chooseBundleDestination();
    }

    @Override
    protected void onSaveInstanceState(Bundle s) {
        super.onSaveInstanceState(s);
        s.putString("format", format);
        s.putString("query", query);
        s.putString("include", include);
        s.putString("exclude", exclude);
        s.putBoolean("case", matchCase);
        s.putBoolean("word", wholeWord);
        s.putBoolean("regex", regex);
        s.putBoolean("unread", unread);
        s.putString("kind", filterKind);
    }

    @Override
    protected void reload() {
        content.removeAllViews();
        switch (route) {
            case "#/search":
                searchPage();
                break;
            case "#/export/bundle":
                doneRefreshing();
                button(
                        content,
                        getString(R.string.graph_export_bundle),
                        this::chooseBundleDestination);
                break;
            case "#/export":
                exports();
                break;
            case "#/myboard":
                Async.run(
                        this,
                        com.masteryip.arkstudio.ui.Async.get(api, "/api/me/board?fresh=1"),
                        data -> {
                            doneRefreshing();
                            board = data;
                            showBoard();
                        },
                        this::showError);
                break;
            default:
                int request = ++generation;
                ensureResourceSurfaceAndLoading();
                final String serverKey = session == null ? "" : session.serverUrl;
                Async.run(this, () -> readResourcesForServer(serverKey, api::get),
                        data -> {
                            if (request != generation) return;
                            doneRefreshing();
                            resourceGraph(data);
                        },
                        error -> {
                            if (request != generation) return;
                            if (resourceSurface == null || error.getStatus() == 401 || error.getStatus() == 403
                                    || "MOBILE_PROJECT_CHANGED".equals(error.getCode())) {
                                closeResourceSurface();
                                showError(error);
                            } else {
                                doneRefreshing();
                                hideResourceLoading();
                                String reason = error.isUnreachable()
                                        ? getString(R.string.state_offline_detail, session.serverUrl) : error.getMessage();
                                resourceSurface.render(resourcePayload("resourceError", reason));
                            }
                        });
        }
    }

    private void button(LinearLayout parent, String text, Runnable action) {
        Button b = Ui.button(this, text, false, false);
        parent.addView(b);
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(action));
    }

    private LinearLayout row(LinearLayout parent, String title, String detail, Runnable open) {
        LinearLayout card = Ui.card(this);
        card.addView(Ui.label(this, title, 15, Ui.text(this), true));
        if (!detail.isEmpty()) {
            TextView d = Ui.small(this, detail);
            card.addView(d);
        }
        if (open != null) Ui.clickable(card, com.masteryip.arkstudio.ui.Async.click(open));
        parent.addView(card, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
        return card;
    }

    private void searchPage() {
        doneRefreshing();
        EditText field =
                Ui.input(
                        this,
                        getString(R.string.global_search),
                        android.text.InputType.TYPE_CLASS_TEXT);
        field.setText(query);
        field.setSingleLine();
        field.setImeOptions(android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH);
        content.addView(field);
        LinearLayout options = Ui.row(this);
        content.addView(options);
        CheckBox cs = option(options, "Aa", matchCase),
                word = option(options, getString(R.string.search_word), wholeWord),
                re = option(options, ".*", regex);
        cs.setContentDescription(getString(R.string.search_case));
        re.setContentDescription(getString(R.string.search_regex));
        LinearLayout patterns = Ui.column(this);
        EditText includes = Ui.input(this, getString(R.string.search_include), 1),
                excludes = Ui.input(this, getString(R.string.search_exclude), 1);
        includes.setSingleLine();
        excludes.setSingleLine();
        includes.setText(include);
        excludes.setText(exclude);
        patterns.addView(includes);
        patterns.addView(excludes);
        button(
                content,
                getString(R.string.search_options),
                () ->
                        patterns.setVisibility(
                                patterns.getVisibility() == android.view.View.VISIBLE
                                        ? android.view.View.GONE
                                        : android.view.View.VISIBLE));
        patterns.setVisibility(
                include.isEmpty() && exclude.isEmpty()
                        ? android.view.View.GONE
                        : android.view.View.VISIBLE);
        content.addView(patterns);
        Button go = Ui.button(this, getString(R.string.global_search), true, false);
        LinearLayout actions = Ui.row(this);
        content.addView(actions);
        actions.addView(go, Ui.lp(0, Ui.WRAP, 1));
        if (!session.isReadOnly()) {
            Button replace = Ui.button(this, getString(R.string.er_replace), false, false);
            actions.addView(replace, Ui.lp(0, Ui.WRAP, 1));
            replace.setOnClickListener(
                    v ->
                            startActivity(
                                    EditorActivity.intent(this, WebRoutes.EDITOR)
                                            .putExtra("replace", true)
                                            .putExtra("query", field.getText().toString())));
        }
        LinearLayout hits = Ui.column(this);
        content.addView(hits);
        Runnable run =
                () -> {
                    query = field.getText().toString().trim();
                    include = includes.getText().toString().trim();
                    exclude = excludes.getText().toString().trim();
                    matchCase = cs.isChecked();
                    wholeWord = word.isChecked();
                    regex = re.isChecked();
                    int ticket = ++generation;
                    hits.removeAllViews();
                    if (query.isEmpty()) return;
                    int[] labels = {
                        R.string.shell_research,
                        R.string.shell_map,
                        R.string.shell_execute,
                        R.string.web_output,
                        R.string.web_settings,
                        R.string.web_editor,
                        R.string.status_inbox,
                        R.string.shell_my_board
                    };
                    String[] routes = {
                        WebRoutes.IDEAS,
                        WebRoutes.MAP,
                        WebRoutes.RUNS,
                        WebRoutes.OUTPUT,
                        WebRoutes.SETTINGS,
                        WebRoutes.EDITOR,
                        "#/inbox",
                        "#/myboard"
                    };
                    for (int i = 0; i < labels.length; i++) {
                        String title = getString(labels[i]), candidate = routes[i];
                        if (title.toLowerCase(java.util.Locale.ROOT)
                                .contains(query.toLowerCase(java.util.Locale.ROOT)))
                            button(hits, title, () -> WorkspaceMenu.open(this, candidate));
                    }
                    String params =
                            "?q="
                                    + ArkClient.enc(query)
                                    + (matchCase ? "&case=1" : "")
                                    + (wholeWord ? "&word=1" : "")
                                    + (regex ? "&regex=1" : "");
                    for (boolean files : new boolean[] {false, true}) {
                        LinearLayout section = Ui.column(this);
                        hits.addView(section);
                        Async.run(
                                this,
                                () ->
                                        api.get(
                                                (files
                                                                ? "/api/workspace/grep"
                                                                : "/api/search/nodes")
                                                        + params
                                                        + (files
                                                                ? "&include="
                                                                        + ArkClient.enc(include)
                                                                        + "&exclude="
                                                                        + ArkClient.enc(exclude)
                                                                : "")),
                                data -> {
                                    if (ticket != generation) return;
                                    JSONArray items = data.optJSONArray(files ? "files" : "nodes");
                                    section.addView(
                                            Ui.heading(
                                                    this,
                                                    getString(
                                                                    files
                                                                            ? R.string.web_files
                                                                            : R.string.search_nodes)
                                                            + " ("
                                                            + (items == null ? 0 : items.length())
                                                            + ")"));
                                    for (int i = 0; items != null && i < items.length(); i++) {
                                        JSONObject item = items.optJSONObject(i);
                                        if (item == null) continue;
                                        JSONArray lines = item.optJSONArray("matches");
                                        StringBuilder preview = new StringBuilder();
                                        for (int j = 0;
                                                lines != null && j < Math.min(4, lines.length());
                                                j++) {
                                            JSONObject line = lines.optJSONObject(j);
                                            if (line == null) continue;
                                            if (preview.length() > 0) preview.append("\n");
                                            preview.append(line.optInt("line"))
                                                    .append("  ")
                                                    .append(
                                                            line.optString(
                                                                    "text",
                                                                    line.optString("preview", "")));
                                        }
                                        LinearLayout card = row(
                                                section,
                                                item.optString(files ? "path" : "title"),
                                                preview.toString(),
                                                () -> {
                                                    if (files)
                                                        startActivity(
                                                                WorkspaceFilesActivity.intent(this)
                                                                        .putExtra(
                                                                                "path",
                                                                                item.optString(
                                                                                        "path"))
                                                                        .putExtra("preview", true));
                                                    else
                                                        ReviewUi.openUnit(
                                                                this,
                                                                item.optString("uid"),
                                                                item.optString("type"));
                                                });
                                        if (files) {
                                            String filePath = item.optString("path");
                                            if (!filePath.isEmpty()) {
                                                ActionSheet.bindLongPress(card, () -> ActionSheet.with(this)
                                                        .title(filePath)
                                                        .add(ActionSheet.Item.of("open", getString(R.string.cm_open_file),
                                                                R.drawable.ic_web_overview, 1,
                                                                com.masteryip.arkstudio.ui.Async.start(this, WorkspaceFilesActivity.intent(this)
                                                                        .putExtra("path", filePath)
                                                                        .putExtra("preview", true))))
                                                        .add(ActionSheet.Item.of("editor", getString(R.string.cm_open_in_editor),
                                                                R.drawable.ic_web_edit, 1,
                                                                com.masteryip.arkstudio.ui.Async.start(this, EditorActivity.intent(this,
                                                                        "#/editor?path=" + Uri.encode(filePath)))))
                                                        .add(ActionSheet.Item.of("copy_path", getString(R.string.run_copy_path),
                                                                R.drawable.ic_web_copy, 2, () -> {
                                                                    ActionSheet.copyToClipboard(this, "Path", filePath);
                                                                    toast(getString(R.string.cm_copied, filePath));
                                                                }))
                                                        .show());
                                            }
                                        } else {
                                            NodeMenu.attach(this, card, item);
                                        }
                                    }
                                },
                                e -> {
                                    if (ticket == generation)
                                        section.addView(stateView(this, e, this::reload));
                                });
                    }
                };
        go.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(run));
        field.setOnEditorActionListener(
                (v, id, e) -> {
                    run.run();
                    return true;
                });
        if (!query.isEmpty()) run.run();
    }

    private CheckBox option(LinearLayout parent, String title, boolean selected) {
        CheckBox box = new CheckBox(this);
        box.setText(title);
        box.setChecked(selected);
        parent.addView(box);
        return box;
    }

    private void showBoard() {
        content.removeAllViews();
        if (board == null) return;
        new GlobalBoardView(this, content, board, filterKind, unread, new GlobalBoardView.Callbacks() {
            @Override
            public void onOpenItem(JSONObject project, JSONObject item, String kind) {
                selectBoardItem(project, item, kind);
            }

            @Override
            public void onEnterProject(JSONObject project) {
                enterBoardProject(project);
            }

            @Override
            public void onFilterChanged(String kind, boolean unreadOnly) {
                filterKind = kind;
                unread = unreadOnly;
            }
        });
    }

    private void enterBoardProject(JSONObject project) {
        String id = project.optString("id");
        if (id.isEmpty()) return;
        if (session.projectId.equals(id)) {
            startActivity(ShellActivity.intent(this, ShellActivity.TAB_HOME));
            finish();
            return;
        }
        HomePage.switchProject(this, project, updated -> {
            BadgeStore.get().invalidate();
            startActivity(ShellActivity.intent(this, ShellActivity.TAB_HOME)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            finish();
        });
    }

    private void selectBoardItem(JSONObject project, JSONObject item, String kind) {
        String id = project.optString("id");
        Intent destination;
        if ("session".equals(kind))
            destination = RunActivity.intent(this, item.optString("id"), item.optString("title"));
        else if ("review".equals(kind) && item.optString("kind").contains("group"))
            destination = ResearchActivity.intent(this, "#/research/review");
        else if (!item.optString("uid").isEmpty())
            destination =
                    "task".equals(item.optString("type"))
                            ? TaskActivity.intent(this, item.optString("uid"))
                            : NodeActivity.intent(this, item.optString("uid"));
        else destination = new Intent(this, InboxActivity.class);
        openProjectDestination(id, project.optString("name"), destination);
    }

    interface ResourceRead {
        JSONObject get(String route) throws ApiException;
    }

    static JSONObject readResources(ResourceRead api) throws ApiException {
        return readResourcesForServer("", api);
    }

    static JSONObject readResourcesForServer(String serverKey, ResourceRead api) throws ApiException {
        String cached = serverKey == null || serverKey.isEmpty() ? null : PREFERRED_RESOURCE_PATH.get(serverKey);
        if (cached != null) {
            try {
                JSONObject fast = api.get(cached);
                boolean valid = "/api/project/support".equals(cached)
                        ? (fast != null && fast.optJSONArray("hosts") != null)
                        : (fast != null && fast.optJSONArray("devices") != null);
                if (valid) return fast;
            } catch (ApiException e) {
                if (e.getStatus() != 404 && e.getStatus() != 405
                        && !(e.getStatus() == 403 && "MOBILE_SCOPE".equals(e.getCode()))) throw e;
                PREFERRED_RESOURCE_PATH.remove(serverKey);
            }
        }
        for (String path : new String[]{"/api/mobile/session/resources", "/api/resources/graph"}) {
            try {
                JSONObject graph = api.get(path);
                if (graph != null && graph.optJSONArray("devices") != null) {
                    if (serverKey != null && !serverKey.isEmpty()) PREFERRED_RESOURCE_PATH.put(serverKey, path);
                    return graph;
                }
            } catch (ApiException e) {
                if (e.getStatus() != 404 && e.getStatus() != 405
                        && !(e.getStatus() == 403 && "MOBILE_SCOPE".equals(e.getCode()))) throw e;
            }
        }
        JSONObject support = api.get("/api/project/support");
        if (support == null || support.optJSONArray("hosts") == null)
            throw new ApiException(502, "RESOURCE_INVENTORY_MISSING", "Missing project resource inventory");
        if (serverKey != null && !serverKey.isEmpty()) PREFERRED_RESOURCE_PATH.put(serverKey, "/api/project/support");
        return support;
    }

    private void ensureResourceSurfaceAndLoading() {
        if (resourceSurface == null) {
            resourceSurface = new ForceSurface(this, this::resourceAction, true);
            resourceSurface.setVisibility(android.view.View.INVISIBLE);
            stage.addView(resourceSurface, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            if (resourceLoadingView == null) {
                resourceLoadingView = new GraphLoadingView(
                        this, getString(R.string.resources_loading), getString(R.string.resources_loading_hint));
                stage.addView(resourceLoadingView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            }
        }
    }

    private void hideResourceLoading() {
        if (resourceLoadingView == null) return;
        final GraphLoadingView target = resourceLoadingView;
        resourceLoadingView = null;
        target.dismiss(() -> stage.removeView(target));
    }

    private void resourceGraph(JSONObject graph) {
        ensureResourceSurfaceAndLoading();
        boolean inventory = graph.optJSONArray("devices") == null && graph.optJSONArray("hosts") != null;
        resourceInventory = inventory ? graph : null;
        resourceSurface.render(resourcePayload(inventory ? "resourceInventory" : "resourceGraph", graph));
    }

    private JSONObject resourcePayload(String key, Object value) {
        try {
            return new JSONObject().put(key, value).put("seq", ++resourceSeq);
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
    }

    private void resourceAction(JSONObject message) {
        switch (message.optString("type")) {
            case "resourcesPainted":
                if (resourceSurface != null) resourceSurface.setVisibility(android.view.View.VISIBLE);
                hideResourceLoading();
                content.removeAllViews();
                refresher.setVisibility(android.view.View.GONE);
                break;
            case "resourcesRefresh":
                ArkClient.clearReadCache();
                reload();
                break;
            case "gpu": WorkspaceMenu.open(this, WebRoutes.GPU); break;
            case "setup": WorkspaceMenu.open(this, "#/settings/setupResources"); break;
            case "checks": TaskBoardActions.graphChecks(this); break;
            case "launch": if (!session.isReadOnly()) new SessionDialogs(this).launch(); break;
            case "newTask": if (!session.isReadOnly()) WorkspaceForms.create(this, "task", this::reload); break;
            case "resourceInventory":
                if (resourceInventory != null) resources(resourceInventory);
                break;
            case "error":
                ++generation;
                closeResourceSurface();
                showError(new ApiException(-1, "RESOURCE_DISPLAY", message.optString("message")));
                break;
            default: break;
        }
    }

    @Override
    protected void onPause() {
        if (resourceSurface != null) {
            resourceSurface.evaluateJavascript("window.arkForce && window.arkForce.setActive(false)", null);
            resourceSurface.onPause();
        }
        super.onPause();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (resourceSurface != null) {
            resourceSurface.onResume();
            resourceSurface.evaluateJavascript("window.arkForce && window.arkForce.setActive(true)", null);
        }
    }

    private void closeResourceSurface() {
        hideResourceLoading();
        if (resourceSurface == null) return;
        resourceSurface.release();
        resourceSurface = null;
        refresher.setVisibility(android.view.View.VISIBLE);
    }

    @Override
    protected void onDestroy() {
        ++generation;
        closeResourceSurface();
        super.onDestroy();
    }

    private void resources(JSONObject data) {
        ScrollView scroll = new ScrollView(this);
        LinearLayout inventory = Ui.column(this);
        scroll.addView(inventory);
        JSONArray hosts = data.optJSONArray("hosts");
        inventory.addView(Ui.heading(this, getString(R.string.resource_devices)));
        for (int i = 0; hosts != null && i < hosts.length(); i++) {
            JSONObject h = hosts.optJSONObject(i);
            if (h == null) continue;
            JSONObject gpu = h.optJSONObject("gpu"), jobs = h.optJSONObject("jobs");
            String text = Labels.of(this, h.optString("state")) + " · " + h.optString("kind");
            if (gpu != null) text += "\nGPU " + gpu.optInt("free") + " / " + gpu.optInt("total");
            if (jobs != null)
                text +=
                        "\n"
                                + getString(
                                        R.string.resource_jobs,
                                        jobs.optInt("running"),
                                        jobs.optInt("queued"));
            if (!h.isNull("last_seen")) text += "\n" + h.optString("last_seen");
            row(
                    inventory,
                    h.optString("label", h.optString("id")),
                    text,
                    gpu == null ? null : () -> WorkspaceMenu.open(this, WebRoutes.GPU));
        }
        JSONObject library = data.optJSONObject("library");
        if (library != null) {
            inventory.addView(Ui.heading(this, getString(R.string.resource_library)));
            String[] keys = {
                "repository",
                "task_space",
                "storage",
                "database",
                "environment",
                "compute",
                "worktree"
            };
            String[] labels = getResources().getStringArray(R.array.resource_kinds);
            for (int i = 0; i < keys.length; i++) {
                if (library.optInt(keys[i]) > 0)
                    inventory.addView(Ui.body(this, labels[i] + "  ·  " + library.optInt(keys[i])));
            }
        }
        button(
                inventory,
                getString(R.string.web_files),
                com.masteryip.arkstudio.ui.Async.start(this, WorkspaceFilesActivity.intent(this)));
        button(inventory, getString(R.string.nav_gpu), () -> WorkspaceMenu.open(this, WebRoutes.GPU));
        new AlertDialog.Builder(this).setTitle(R.string.shell_resources).setView(scroll)
                .setPositiveButton(android.R.string.ok, null).show();
    }

    private void exports() {
        doneRefreshing();
        String[] formats = {"json", "markdown", "csv", "svg"};
        String[] mime = {"application/json", "text/markdown", "text/csv", "image/svg+xml"};
        for (int i = 0; i < formats.length; i++) {
            final int index = i;
            button(
                    content,
                    formats[i].equals("markdown")
                            ? "Markdown"
                            : formats[i].toUpperCase(java.util.Locale.ROOT),
                    () -> {
                        format = formats[index];
                        startActivityForResult(
                                new Intent(Intent.ACTION_CREATE_DOCUMENT)
                                        .addCategory(Intent.CATEGORY_OPENABLE)
                                        .setType(mime[index])
                                        .putExtra(
                                                Intent.EXTRA_TITLE,
                                                session.projectName
                                                        + "."
                                                        + ("markdown".equals(format)
                                                                ? "md"
                                                                : format)),
                                71);
                    });
        }
    }

    private String selectedBundle() {
        String project = getIntent().getStringExtra("bundle_project");
        return session.projectId.equals(project)
                ? GraphNodeActions.bundlePath(
                        getIntent().getStringArrayListExtra("bundle_units"),
                        getIntent().getIntExtra("bundle_depth", -1),
                        project)
                : "";
    }

    private void chooseBundleDestination() {
        if (selectedBundle().isEmpty()) {
            toast(getString(R.string.graph_empty_selection));
            return;
        }
        startActivityForResult(
                new Intent(Intent.ACTION_CREATE_DOCUMENT)
                        .addCategory(Intent.CATEGORY_OPENABLE)
                        .setType("application/zip")
                        .putExtra(Intent.EXTRA_TITLE, "ark-bundle.zip"),
                SAVE_BUNDLE);
    }

    @Override
    protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code, result, data);
        if (code == SAVE_BUNDLE) {
            if (result != RESULT_OK || data == null || data.getData() == null) {
                finish();
                return;
            }
            String path = selectedBundle();
            if (path.isEmpty()) {
                toast(getString(R.string.graph_empty_selection));
                finish();
                return;
            }
            Uri destination = data.getData();
            Async.run(
                    this,
                    () -> {
                        WorkspaceFilesActivity.copyDocument(this, api, path, destination);
                        return true;
                    },
                    ok -> {
                        toast(getString(R.string.run_file_saved));
                        finish();
                    },
                    this);
            return;
        }
        if (code != 71
                || result != RESULT_OK
                || data == null
                || data.getData() == null
                || format == null) return;
        Uri to = data.getData();
        String path =
                "/api/export?format="
                        + ArkClient.enc(format)
                        + "&project="
                        + ArkClient.enc(session.projectId);
        Async.run(
                this,
                () -> {
                    WorkspaceFilesActivity.copyDocument(this, api, path, to);
                    return true;
                },
                com.masteryip.arkstudio.ui.Async.toastDone(this, R.string.run_file_saved),
                this);
    }
}
