/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.Spinner;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.TreeSet;

/** Project map and topic/line graph share the renderer and the same native detail routes. */
public class GraphActivity extends BaseActivity implements GraphCanvas.Listener {
    private GraphModel graph;
    private GraphModel.Scene scene;
    private GraphModel.Mode mode = GraphModel.Mode.FORCE;
    private GraphModel.Direction direction = GraphModel.Direction.ALL;
    private String ref = "",
            selected = "",
            query = "",
            type = "",
            status = "",
            relation = "",
            linkSource = "";
    private String linePrefix;
    private GraphCanvas surface;
    private ForceSurface force;
    private View nativeBar, topRule, bottomRule, zoomBar, toolbarFilter;
    private android.widget.ImageView toolbarFilterIcon;
    private TextView toolbarFilterBadge;
    private int activeFilterCount;
    private boolean filtersPanelOpen;
    private String forceCamera;
    private String initialLocate;
    private LinearLayout footer;
    private FrameLayout frame;
    private View overlay;
    private com.masteryip.arkstudio.ui.GraphLoadingView loadingView;
    private boolean forcePainted;
    private TextView layoutButton, filterButton;
    private SharedPreferences prefs;
    private int fetchGeneration, layoutGeneration;
    private String snapshotSignature = "";
    private Bundle savedCamera;

    static Intent map(Context c) {
        return new Intent(c, GraphActivity.class);
    }

    public static Intent topic(Context c, String ref, boolean exact) {
        return map(c).putExtra("ref", ref).putExtra("exact", exact);
    }

    public static Intent local(Context c, String uid) {
        return map(c).putExtra("focus", uid);
    }

    static String dataPath(String ref, boolean exact) {
        if (ref.isEmpty()) return "/api/graph/snapshot?bodies=0";
        if (!ref.contains(":")) return "/api/units/" + ArkClient.enc(ref) + "/members";
        StringBuilder path = new StringBuilder("/api/project/branch-topic?");
        for (String tag : ref.trim().split("\\s+")) {
            int colon = tag.indexOf(':');
            if (colon < 0 || colon == tag.length() - 1) continue;
            if (path.charAt(path.length() - 1) != '?') path.append('&');
            path.append("name=").append(ArkClient.enc(tag.substring(colon + 1)));
        }
        if (exact) path.append("&exact=1");
        return path.toString();
    }

    protected boolean isPrimaryMap() {
        return false;
    }

    protected void registerTabBack() {}

    protected void locateOnLiveMap(String uid) {
        if (uid == null || uid.isEmpty()) return;
        selected = uid;
        initialLocate = uid;
        if (force != null && usesSharedGraph()) force.locate(uid);
    }

    static String snapshotSignature(JSONObject data) {
        if (data == null) return "";
        String cursor = data.optString("cursor", "");
        if (!cursor.isEmpty()) return "cursor:" + cursor;
        StringBuilder sb = new StringBuilder();
        JSONObject topic = data.optJSONObject("topic");
        if (topic != null) {
            sb.append("T|").append(topic.optString("uid"))
                    .append('|').append(topic.optString("title"))
                    .append('|').append(topic.optString("updated_at")).append('\n');
        }
        org.json.JSONArray units = data.optJSONArray("nodes");
        if (units == null) units = data.optJSONArray("members");
        if (units != null) {
            for (int i = 0; i < units.length(); i++) {
                JSONObject u = units.optJSONObject(i);
                if (u == null) continue;
                sb.append("N|").append(u.optString("uid"))
                        .append('|').append(u.optString("id"))
                        .append('|').append(u.optString("updated_at"))
                        .append('|').append(u.optString("status"))
                        .append('|').append(u.optString("type"))
                        .append('|').append(u.optString("title")).append('\n');
            }
        }
        org.json.JSONArray edges = data.optJSONArray("edges");
        if (edges != null) {
            for (int i = 0; i < edges.length(); i++) {
                JSONObject e = edges.optJSONObject(i);
                if (e == null || e.optBoolean("hidden")) continue;
                sb.append("E|").append(e.optString("id"))
                        .append('|').append(e.optString("source"))
                        .append('>').append(e.optString("target"))
                        .append('|').append(e.optString("relation")).append('\n');
            }
        }
        try {
            java.security.MessageDigest digest = java.security.MessageDigest.getInstance("SHA-256");
            byte[] hash = digest.digest(sb.toString().getBytes(java.nio.charset.StandardCharsets.UTF_8));
            StringBuilder hex = new StringBuilder("hash:");
            for (byte b : hash) hex.append(String.format(Locale.US, "%02x", b & 0xff));
            return hex.toString();
        } catch (java.security.NoSuchAlgorithmException impossible) {
            return "raw:" + sb.toString().hashCode();
        }
    }

    static boolean shouldSkipReload(boolean resuming, boolean hasScene, String visibleSignature, String nextSignature) {
        return resuming
                && hasScene
                && visibleSignature != null
                && !visibleSignature.isEmpty()
                && visibleSignature.equals(nextSignature);
    }

    private SharedPreferences openPrefs(String focus, String initialType) {
        String scope =
                session.serverUrl
                        + "|"
                        + session.user
                        + "|"
                        + session.projectId
                        + "|"
                        + ref
                        + "|"
                        + getIntent().getBooleanExtra("exact", false)
                        + "|"
                        + (focus == null ? "" : focus)
                        + "|"
                        + (initialType == null ? "" : initialType);
        return getSharedPreferences("graph-" + android.net.Uri.encode(scope), MODE_PRIVATE);
    }

    @Override
    protected String workspaceWebRoute() {
        return WebRoutes.MAP;
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        ref = getIntent().getStringExtra("ref");
        if (ref == null) ref = "";
        String focus = getIntent().getStringExtra("focus");
        String initialType = getIntent().getStringExtra("type");
        prefs = openPrefs(focus, initialType);
        String modeName =
                state == null ? prefs.getString("mode", "FORCE") : state.getString("mode", "FORCE");
        try {
            mode = GraphModel.Mode.valueOf(modeName);
        } catch (IllegalArgumentException ignored) {
        }
        selected =
                state == null
                        ? prefs.getString("selected", focus == null ? "" : focus)
                        : state.getString("selected", "");
        String locate = getIntent().getStringExtra("locate");
        query = read(state, "query");
        type = read(state, "type");
        status = read(state, "status");
        relation = read(state, "relation");
        if (state == null && !prefs.contains("type") && initialType != null) type = initialType;
        String dir =
                state == null
                        ? prefs.getString("direction", focus == null ? "ALL" : "BOTH")
                        : state.getString("direction", "ALL");
        try {
            direction = GraphModel.Direction.valueOf(dir);
        } catch (IllegalArgumentException ignored) {
        }
        if (state == null && locate != null) {
            selected = initialLocate = locate;
            query = type = status = relation = "";
            direction = GraphModel.Direction.ALL;
        }
        if (state != null) {
            savedCamera = state.getBundle("camera");
            linkSource = state.getString("linkSource", "");
        } else if (prefs.contains("zoom")) {
            savedCamera = new Bundle();
            for (String k : new String[] {"cx", "cy", "zoom"})
                savedCamera.putFloat(k, prefs.getFloat(k, 1));
        }
        if (ref.isEmpty() && focus == null)
            buildWorkspaceFrame(getString(R.string.shell_map), MobileWorkspaceBar.Workspace.MAP);
        else buildFrame(ref.isEmpty() ? focus : ref, true);
        if (ref.isEmpty() && focus == null) {
            FrameLayout wrap = new FrameLayout(this);
            wrap.setContentDescription(getString(R.string.graph_filter));
            toolbarFilterIcon = new android.widget.ImageView(this);
            toolbarFilterIcon.setImageResource(R.drawable.ic_web_filter);
            toolbarFilterIcon.setColorFilter(Ui.muted(this));
            int inset = Ui.dp(this, 7);
            int vertical = Ui.dp(this, 13);
            toolbarFilterIcon.setPadding(inset, vertical, inset, vertical);
            wrap.addView(toolbarFilterIcon, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            toolbarFilterBadge = Ui.label(this, "", 9.5f, Ui.color(this, R.color.ark_on_accent), true);
            toolbarFilterBadge.setGravity(Gravity.CENTER);
            toolbarFilterBadge.setMinWidth(Ui.dp(this, 14));
            toolbarFilterBadge.setPadding(Ui.dp(this, 3), 0, Ui.dp(this, 3), 0);
            toolbarFilterBadge.setBackground(Ui.rounded(Ui.primaryBtn(this), 0, this, 9));
            toolbarFilterBadge.setVisibility(View.GONE);
            FrameLayout.LayoutParams badgeLp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.dp(this, 14), Gravity.TOP | Gravity.END);
            badgeLp.topMargin = Ui.dp(this, 6);
            badgeLp.setMarginEnd(Ui.dp(this, 1));
            wrap.addView(toolbarFilterBadge, badgeLp);
            Ui.clickable(wrap, v -> filters());
            toolbarFilter = wrap;
            actions.addView(toolbarFilter, Math.max(0, actions.getChildCount() - 1),
                    Ui.lp(Ui.dp(this, 32), Ui.dp(this, 44)));
            updateFilterBadge();
        }
        if (!ref.isEmpty() || focus != null)
            addIconAction(
                    R.drawable.ic_web_refresh, getString(R.string.graph_refresh), v -> reload());
        stage.removeAllViews();
        LinearLayout body = Ui.column(this);
        stage.addView(body);
        LinearLayout bar = strip(body);
        nativeBar = (View) bar.getParent();
        layoutButton = action(bar, "", this::chooseMode);
        filterButton = action(bar, getString(R.string.graph_filter), this::filters);
        action(bar, getString(R.string.graph_find), () -> find(false));
        if (ref.isEmpty())
            action(
                    bar,
                    getString(R.string.graph_list),
                    () ->
                            startActivity(
                                    NodeBrowserActivity.intent(this, WebRoutes.MAP)
                                            .putExtra("graph_list", true)));
        topRule = Ui.divider(this);
        body.addView(topRule);
        frame = new FrameLayout(this);
        body.addView(frame, Ui.lp(Ui.MATCH, 0, 1));
        surface = new GraphCanvas(this, this);
        frame.addView(surface, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        LinearLayout zoom = Ui.row(this);
        zoom.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 12));
        TextView minus = action(zoom, "−", () -> zoomBy(1 / 1.45f));
        minus.setContentDescription(getString(R.string.graph_zoom_out));
        TextView plus = action(zoom, "+", () -> zoomBy(1.45f));
        plus.setContentDescription(getString(R.string.graph_zoom_in));
        action(
                zoom,
                getString(R.string.graph_fit),
                surface::fit);
        FrameLayout.LayoutParams zl =
                new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        zl.setMargins(0, 0, Ui.dp(this, 10), Ui.dp(this, 10));
        zoomBar = zoom;
        frame.addView(zoom, zl);
        bottomRule = Ui.divider(this);
        body.addView(bottomRule);
        footer = Ui.column(this);
        body.addView(footer);
        forceCamera = prefs.getString("forceCamera", null);
        if (state != null) forceCamera = state.getString("forceCamera", forceCamera);
        modeLabel();
        registerTabBack();
        updateSurfaces();
        summary();
        if (state == null && getIntent().getBooleanExtra("settings_layout", false)) chooseMode();
    }

    private boolean usesSharedGraph() { return mode != GraphModel.Mode.GANTT; }

    private void updateSurfaces() {
        boolean show = usesSharedGraph();
        int chrome = show ? View.GONE : View.VISIBLE;
        if (toolbarFilter != null) {
            toolbarFilter.setVisibility(show ? View.VISIBLE : View.GONE);
            subtitleView.setVisibility(show ? View.GONE : View.VISIBLE);
        }
        for (View view : new View[]{nativeBar, topRule, zoomBar, bottomRule, footer}) view.setVisibility(chrome);
        surface.setVisibility(show ? View.GONE : View.VISIBLE);
        if (show && force == null) {
            force = new ForceSurface(this, this::forceEvent);
            frame.addView(force, 0, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        if (force != null) force.setVisibility(show ? View.VISIBLE : View.GONE);
    }

    private void updateFilterBadge() {
        if (toolbarFilter == null || toolbarFilterIcon == null || toolbarFilterBadge == null) return;
        boolean highlighted = activeFilterCount > 0 || filtersPanelOpen;
        toolbarFilterIcon.setColorFilter(highlighted ? Ui.color(this, R.color.ark_link) : Ui.muted(this));
        if (activeFilterCount > 0) {
            toolbarFilterBadge.setText(activeFilterCount > 9 ? "9+" : String.valueOf(activeFilterCount));
            toolbarFilterBadge.setVisibility(View.VISIBLE);
            toolbarFilter.setContentDescription(getString(R.string.graph_filter_active_desc, activeFilterCount));
        } else {
            toolbarFilterBadge.setVisibility(View.GONE);
            toolbarFilter.setContentDescription(getString(R.string.graph_filter));
        }
    }

    private void forceEvent(JSONObject event) {
        if (!usesSharedGraph()) return;
        String action = event.optString("type"), uid = event.optString("uid");
        if ("filtersChanged".equals(action)) {
            activeFilterCount = Math.max(0, event.optInt("count", 0));
            filtersPanelOpen = event.optBoolean("open", filtersPanelOpen);
            updateFilterBadge();
            return;
        }
        if ("filtersOpen".equals(action)) {
            filtersPanelOpen = event.optBoolean("open", false);
            updateFilterBadge();
            return;
        }
        if ("painted".equals(action)) {
            forcePainted = true;
            hideLoadingView();
            return;
        }
        if (graph == null) return;
        GraphModel.Node node = graph.nodes.get(uid);
        switch (action) {
            case "camera":
                JSONObject position = event.optJSONObject("camera");
                if (position != null && position.has("pan") && position.has("zoom"))
                    forceCamera = position.toString();
                return;
            case "open":
                if (node != null) open(node);
                else if (uid.matches("[A-Za-z]+-[0-9]+")) ReviewUi.openUnit(this, uid, event.optString("kind"));
                return;
            case "refreshGraph": reload(); return;
            case "topic": if (!uid.isEmpty()) startActivity(ResearchActivity.topic(this, uid)); return;
            case "locateInMap":
                if (!uid.isEmpty()) startActivity(WorkspaceMapActivity.open(this).putExtra("locate", uid));
                return;
            case "media": {
                String url = event.optString("url", "");
                if (url.startsWith("/api/media/") || url.startsWith("http://") || url.startsWith("https://")) {
                    startActivity(MediaActivity.intent(this, url, event.optString("caption", ""), event.optString("kind", "")));
                }
                return;
            }
            case "select":
                select(node);
                if (node != null) open(node);
                else if (uid.matches("[A-Za-z]+-[0-9]+")) ReviewUi.openUnit(this, uid, event.optString("kind"));
                return;
            case "menu": if (node != null) menu(node); return;
            case "checks": TaskBoardActions.graphChecks(this); return;
            case "newClaim": WorkspaceForms.create(this, "claim", this::reload); return;
            case "create": WorkspaceForms.create(this, "note", this::reload); return;
            case "filter": filters(); return;
            case "find": find(false); return;
            case "list":
                startActivity(NodeBrowserActivity.intent(this, WebRoutes.MAP).putExtra("graph_list", true));
                return;
            case "gantt": switchLayout(GraphModel.Mode.GANTT); return;
            case "layout":
                GraphModel.Mode choice = GraphModel.fromWebLayout(event.optString("layout"));
                if (choice != null) {
                    // The Web control has just changed the live graph. A new setData would cancel its final fit.
                    mode = choice;
                    modeLabel();
                }
                return;
            case "edit":
                if (uid.matches("[A-Za-z]+-[0-9]+") && !session.isReadOnly()) startActivity(EditorActivity.unit(this, uid));
                return;
            case "rename":
                if (node == null || session.isReadOnly()) return;
                String title = event.optString("title").trim();
                if (title.isEmpty()) rename(node);
                else call(() -> api.patch("/api/units/" + ArkClient.enc(uid),
                        new JSONObject().put("title", title)), ignored -> reload());
                return;
            case "link":
                if (node == null || session.isReadOnly()) return;
                String other = event.optString("other");
                if (graph.nodes.containsKey(other)) link(uid, other);
                else { linkSource = uid; find(true); }
                return;
            case "unlink":
                if (session.isReadOnly()) return;
                long id = event.optLong("id", -1);
                for (GraphModel.Edge edge : graph.edges) {
                    if (edge.id != id) continue;
                    new ArkDialogs.Platform(this).setTitle(R.string.delete)
                            .setMessage(edge.source.uid + " → " + edge.target.uid + " · " + Labels.of(this, edge.kind))
                            .setNegativeButton(android.R.string.cancel, null)
                            .setPositiveButton(R.string.delete, (d, i) ->
                                    call(() -> api.delete("/api/links/" + id), ignored -> reload())).show();
                    break;
                }
                return;
            case "history":
                if (uid.matches("[A-Za-z]+-[0-9]+")) GraphNodeActions.history(this, uid);
                return;
            case "export":
                org.json.JSONArray list = event.optJSONArray("uids");
                List<String> units = new ArrayList<>();
                for (int i = 0; list != null && i < list.length(); i++) {
                    String item = list.optString(i);
                    if (graph.nodes.containsKey(item)) units.add(item);
                }
                if (!units.isEmpty()) GraphNodeActions.export(this, units, event.optInt("depth") == 1 ? 1 : 0);
                return;
            case "edge":
                GraphModel.Node destination = graph.nodes.get(event.optString("other"));
                if (node != null && destination != null) {
                    ActionSheet.pick(
                            this,
                            Labels.of(this, event.optString("relation")),
                            new String[] {
                                node.uid + " · " + node.title,
                                destination.uid + " · " + destination.title
                            },
                            i -> open(i == 0 ? node : destination));
                }
                return;
            case "error": toast(event.optString("message")); return;
        }
    }

    private void switchLayout(GraphModel.Mode target) {
        boolean wasShared = usesSharedGraph();
        if (wasShared && target != GraphModel.Mode.GANTT) {
            mode = target;
            modeLabel();
            if (force != null) force.setLayoutMode(GraphModel.webLayout(target));
            return;
        }
        mode = target;
        savedCamera = null;
        modeLabel();
        render(true);
        if (!wasShared && target != GraphModel.Mode.GANTT && force != null) {
            force.setLayoutMode(GraphModel.webLayout(target));
        }
    }

    private void zoomBy(float by) {
        surface.zoom(by);
    }

    private String read(Bundle state, String key) {
        return state == null ? prefs.getString(key, "") : state.getString(key, "");
    }

    private LinearLayout strip(LinearLayout parent) {
        HorizontalScrollView scroll = new HorizontalScrollView(this);
        scroll.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        scroll.addView(row);
        parent.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));
        return row;
    }

    private TextView action(LinearLayout row, String label, Runnable fn) {
        TextView b = Ui.label(this, label, 13, Ui.accent(this), true);
        b.setGravity(Gravity.CENTER);
        b.setPadding(Ui.dp(this, 10), 0, Ui.dp(this, 10), 0);
        b.setMinWidth(Ui.dp(this, 44));
        b.setMinHeight(Ui.dp(this, 44));
        b.setSingleLine();
        Ui.clickable(b, v -> fn.run());
        row.addView(b, Ui.lp(Ui.WRAP, Ui.dp(this, 44)));
        return b;
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ready() || surface == null) return;
        com.masteryip.arkstudio.data.AccountSession active = com.masteryip.arkstudio.platform.Accounts.active(this);
        if (active == null) {
            frame.setVisibility(View.INVISIBLE);
            toServers(null);
            return;
        }
        boolean sessionChanged = !session.serverUrl.equals(active.serverUrl)
                || !session.projectId.equals(active.projectId)
                || !session.user.equals(active.user)
                || !session.token.equals(active.token)
                || !session.permission.equals(active.permission)
                || !session.projectAccess.equals(active.projectAccess);
        if (sessionChanged) {
            if (isPrimaryMap()) {
                session = active;
                api = com.masteryip.arkstudio.platform.Accounts.client(active);
                prefs = openPrefs(null, null);
                ++fetchGeneration;
                ++layoutGeneration;
                graph = null;
                scene = null;
                snapshotSignature = "";
                linePrefix = null;
                forceCamera = prefs.getString("forceCamera", null);
                selected = prefs.getString("selected", "");
                activeFilterCount = 0;
                filtersPanelOpen = false;
                updateFilterBadge();
                updateAccountHeader();
                frame.setVisibility(View.VISIBLE);
                if (force != null) {
                    force.onResume();
                    force.resetEnvironment();
                    force.refreshAppearance(this);
                }
                loadGraph(false);
                return;
            }
            frame.setVisibility(View.INVISIBLE);
            startActivity(ShellActivity.intent(this, ShellActivity.TAB_HOME)
                    .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            finish();
            return;
        }
        if (force != null) force.onResume();
        loadGraph(true);
    }

    @Override
    protected void reload() {
        loadGraph(false);
    }

    private void loadGraph(boolean resuming) {
        final int id = ++fetchGeneration;
        final String visibleSignature = resuming && scene != null ? snapshotSignature : "";
        if (graph == null) showLoadingView();
        final String previousPrefix = linePrefix;
        Async.run(
                this,
                () -> {
                    boolean revisionChanged = false;
                    if (resuming && ref.isEmpty() && visibleSignature.startsWith("cursor:")) {
                        try {
                            JSONObject rev = api.getFresh("/api/revision");
                            String revCursor = rev.optString("cursor", "");
                            if (!revCursor.isEmpty()) {
                                if (visibleSignature.equals("cursor:" + revCursor)) return null;
                                revisionChanged = true;
                            }
                        } catch (ApiException e) {
                            if (e.isSignedOut() || e.getStatus() == 401 || e.getStatus() == 403
                                    || "MOBILE_PROJECT_CHANGED".equals(e.getCode())) throw e;
                            // Fall through to full snapshot check if /api/revision is unavailable.
                        }
                    }
                    String path = dataPath(ref, getIntent().getBooleanExtra("exact", false));
                    JSONObject data = revisionChanged ? api.getFresh(path) : api.get(path);
                    String signature = snapshotSignature(data);
                    if (shouldSkipReload(resuming, scene != null, visibleSignature, signature)) return null;
                    String prefix = previousPrefix;
                    if (prefix == null) {
                        if (ref.contains(":")) prefix = ref.substring(0, ref.indexOf(':'));
                        else {
                            prefix = "branch";
                            try {
                                JSONObject project = api.get("/api/project");
                                JSONObject settings = project.optJSONObject("settings");
                                if (settings == null && project.optJSONObject("manifest") != null)
                                    settings =
                                            project.optJSONObject("manifest")
                                                    .optJSONObject("settings");
                                if (settings == null && project.optJSONObject("project") != null)
                                    settings =
                                            project.optJSONObject("project")
                                                    .optJSONObject("settings");
                                JSONObject branches =
                                        settings == null
                                                ? null
                                                : settings.optJSONObject("branches");
                                if (branches != null)
                                    prefix = branches.optString("prefix", "branch");
                            } catch (ApiException ignored) {
                                /* Legacy projects use branch: tags. */
                            }
                        }
                    }
                    return new Object[] {
                        new GraphModel(data, prefix), prefix, data.optJSONObject("topic"), signature
                    };
                },
                result -> {
                    if (id != fetchGeneration) return;
                    doneRefreshing();
                    if (result == null) return;
                    snapshotSignature = (String) result[3];
                    graph = (GraphModel) result[0];
                    linePrefix = (String) result[1];
                    JSONObject topic = (JSONObject) result[2];
                    if (topic != null) titleView.setText(topic.optString("title", ref));
                    if (!graph.nodes.containsKey(selected)) {
                        selected = "";
                        direction = GraphModel.Direction.ALL;
                    }
                    render(scene == null && savedCamera == null);
                },
                error -> {
                    if (id != fetchGeneration) return;
                    doneRefreshing();
                    if (scene != null && (error.isNetwork() || error.getStatus() >= 500)) {
                        toastError(error);
                        return;
                    }
                    if (error.getStatus() == 401 || error.getStatus() == 403 ||
                            "MOBILE_PROJECT_CHANGED".equals(error.getCode())) {
                        ++layoutGeneration;
                        graph = null;
                        scene = null;
                        snapshotSignature = "";
                        surface.setVisibility(View.INVISIBLE);
                        if (force != null) force.setVisibility(View.INVISIBLE);
                    }
                    showOverlay(stateView(this, error, this::reload));
                });
    }

    private void showLoadingView() {
        if (overlay != null) {
            frame.removeView(overlay);
            overlay = null;
        }
        if (loadingView == null) {
            loadingView = new com.masteryip.arkstudio.ui.GraphLoadingView(
                    this, getString(R.string.graph_loading), getString(R.string.graph_loading_hint));
            frame.addView(loadingView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        } else {
            loadingView.setAlpha(1f);
            loadingView.setVisibility(View.VISIBLE);
            loadingView.bringToFront();
        }
    }

    private void hideLoadingView() {
        if (loadingView == null) return;
        final com.masteryip.arkstudio.ui.GraphLoadingView target = loadingView;
        loadingView = null;
        target.dismiss(() -> frame.removeView(target));
    }

    private void showOverlay(View v) {
        hideLoadingView();
        if (overlay != null) frame.removeView(overlay);
        overlay = v;
        if (v != null) {
            v.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 14));
            v.setElevation(Ui.dp(this, 2));
            v.setPadding(Ui.dp(this, 18), Ui.dp(this, 14), Ui.dp(this, 18), Ui.dp(this, 14));
            frame.addView(v, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP, Gravity.CENTER));
        }
    }

    private void render(boolean fit) {
        updateSurfaces();
        if (graph == null) return;
        boolean shared = usesSharedGraph();
        int id = ++layoutGeneration;
        GraphModel data = graph;
        GraphModel.Mode layout = mode;
        GraphModel.Direction scope = direction;
        String q = query, t = type, st = status, r = relation, uid = selected;
        Async.run(
                this,
                () -> data.layout(shared ? GraphModel.Mode.FORCE : layout, q, t, st, r, uid, scope, !shared),
                next -> {
                    if (id != layoutGeneration) return;
                    scene = next;
                    if (shared) {
                        JSONObject payload = ForceSurface.payload(data, scene,
                                session.serverUrl + "/" + session.user + "/" + session.projectId + "/map/" + ref,
                                selected, !ref.isEmpty() || getIntent().hasExtra("focus"), null, null);
                        try {
                            payload.put("layout", GraphModel.webLayout(layout));
                            payload.put("topic", ref);
                            if (forceCamera != null) payload.put("camera", new JSONObject(forceCamera));
                            if (initialLocate != null) payload.put("locate", initialLocate);
                        } catch (org.json.JSONException ignored) { forceCamera = null; }
                        force.render(payload);
                    } else surface.scene(scene, fit);
                    if (!shared && savedCamera != null) {
                        surface.restore(savedCamera);
                        savedCamera = null;
                    }
                    surface.select(selected, false);
                    if (scene.boxes.isEmpty()) {
                        showOverlay(Ui.body(this, getString(R.string.graph_empty)));
                    } else if (!shared || forcePainted) {
                        showOverlay(null);
                    }
                    summary();
                    modeLabel();
                },
                error -> {
                    if (id == layoutGeneration)
                        showOverlay(stateView(this, error, () -> render(fit)));
                });
    }

    private void modeLabel() {
        layoutButton.setText(
                getResources().getStringArray(R.array.graph_modes)[mode.ordinal()] + " ▾");
        boolean active =
                !query.isEmpty()
                        || !type.isEmpty()
                        || !status.isEmpty()
                        || !relation.isEmpty()
                        || direction != GraphModel.Direction.ALL;
        filterButton.setText(getString(R.string.graph_filter) + (active ? " •" : ""));
    }

    private void chooseMode() {
        ActionSheet.choose(
                this,
                null,
                getResources().getStringArray(R.array.graph_modes),
                mode.ordinal(),
                i -> switchLayout(GraphModel.Mode.values()[i]));
    }

    private void summary() {
        footer.removeAllViews();
        if (scene == null) return;
        GraphModel.Node n = graph.nodes.get(selected);
        TextView line =
                Ui.oneLine(
                        Ui.label(
                                this,
                                n == null
                                        ? getString(
                                                R.string.graph_count,
                                                scene.boxes.size(),
                                                scene.links.size())
                                        : n.uid + " · " + n.title,
                                13,
                                n == null ? Ui.muted(this) : Ui.text(this),
                                n != null));
        int pad = Ui.dp(this, 12);
        line.setPadding(pad, Ui.dp(this, 7), pad, Ui.dp(this, 7));
        footer.addView(line);
        if (n == null) return;
        LinearLayout bar = strip(footer);
        action(bar, getString(R.string.graph_open), () -> open(n));
        action(bar, getString(R.string.graph_scope), this::chooseDirection);
        action(bar, getString(R.string.graph_menu), () -> menu(n));
    }

    @Override
    public void select(GraphModel.Node n) {
        if (n == null && direction != GraphModel.Direction.ALL) return;
        selected = n == null ? "" : n.uid;
        surface.select(selected, false);
        summary();
        if (direction != GraphModel.Direction.ALL) render(true);
    }

    @Override
    public void open(GraphModel.Node n) {
        startActivity(
                "task".equals(n.type)
                        ? TaskActivity.intent(this, n.uid)
                        : NodeActivity.intent(this, n.uid));
    }

    private void chooseDirection() {
        if (selected.isEmpty()) {
            toast(getString(R.string.graph_choose));
            return;
        }
        ActionSheet.choose(
                this,
                R.string.graph_direction,
                getResources().getStringArray(R.array.graph_directions),
                direction.ordinal(),
                i -> {
                    direction = GraphModel.Direction.values()[i];
                    render(true);
                });
    }

    private List<String> options(Set<String> set) {
        List<String> options = new ArrayList<>();
        options.add("");
        options.addAll(set);
        return options;
    }

    private Spinner chooser(LinearLayout form, int heading, List<String> choices, String current) {
        form.addView(Ui.heading(this, getString(heading)));
        Spinner spin = new Spinner(this);
        List<String> labels = new ArrayList<>();
        for (String v : choices)
            labels.add(v.isEmpty() ? getString(R.string.graph_all) : Labels.of(this, v));
        ArrayAdapter<String> a =
                new ArrayAdapter<>(this, android.R.layout.simple_spinner_item, labels);
        a.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        spin.setAdapter(a);
        spin.setSelection(Math.max(0, choices.indexOf(current)));
        form.addView(spin);
        return spin;
    }

    private void filters() {
        if (graph == null) return;
        if (usesSharedGraph() && ref.isEmpty() && !getIntent().hasExtra("focus") && force != null) {
            force.toggleFilters();
            return;
        }
        LinearLayout form = Ui.column(this);
        int pad = Ui.dp(this, 18);
        form.setPadding(pad, 0, pad, 0);
        EditText search =
                Ui.input(this, getString(R.string.graph_query), InputType.TYPE_CLASS_TEXT);
        search.setText(query);
        form.addView(search);
        Set<String> types = new TreeSet<>(),
                statuses = new TreeSet<>(),
                relations = new TreeSet<>();
        for (GraphModel.Node n : graph.nodes.values()) {
            types.add(n.type);
            statuses.add(n.status);
        }
        for (GraphModel.Edge e : graph.edges) relations.add(e.kind);
        List<String> ts = options(types), ss = options(statuses), rs = options(relations);
        Spinner t = chooser(form, R.string.graph_type, ts, type),
                st = chooser(form, R.string.graph_status, ss, status);
        Spinner r = chooser(form, R.string.graph_relation, rs, relation);
        android.widget.ScrollView wrap = new android.widget.ScrollView(this);
        wrap.addView(form);
        new ArkDialogs.Platform(this)
                .setTitle(R.string.graph_filter_title)
                .setView(wrap)
                .setNegativeButton(R.string.cancel, null)
                .setNeutralButton(
                        R.string.graph_reset,
                        (d, i) -> {
                            query = type = status = relation = "";
                            direction = GraphModel.Direction.ALL;
                            render(true);
                        })
                .setPositiveButton(
                        R.string.graph_apply,
                        (d, i) -> {
                            query = search.getText().toString().trim();
                            type = ts.get(t.getSelectedItemPosition());
                            status = ss.get(st.getSelectedItemPosition());
                            relation = rs.get(r.getSelectedItemPosition());
                            render(true);
                        })
                .show();
    }

    /** Searchable native list doubles as a keyboard / TalkBack alternative to touch hit testing. */
    private void find(boolean linking) {
        if (graph == null) return;
        LinearLayout form = Ui.column(this);
        form.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 6));
        EditText input = Ui.input(this, getString(R.string.graph_query), InputType.TYPE_CLASS_TEXT);
        input.setSingleLine(true);
        input.setTextSize(13f);
        input.setPadding(Ui.dp(this, 10), Ui.dp(this, 7), Ui.dp(this, 10), Ui.dp(this, 7));
        form.addView(input, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        ListView list = new ListView(this);
        Ui.styleCompactListView(this, list);
        int maxH = Math.round(getResources().getDisplayMetrics().heightPixels * 0.48f);
        form.addView(list, Ui.lp(Ui.MATCH, maxH));
        List<GraphModel.Node> matches = new ArrayList<>();
        List<GraphModel.Node> pool = new ArrayList<>();
        if (linking) pool.addAll(graph.nodes.values());
        else if (scene != null) for (GraphModel.Box box : scene.boxes) pool.add(box.node);
        ArrayAdapter<GraphModel.Node> adapter = new ArrayAdapter<GraphModel.Node>(this, 0, matches) {
            @Override
            public View getView(int position, View convertView, android.view.ViewGroup parent) {
                GraphModel.Node node = getItem(position);
                if (node == null) return new View(GraphActivity.this);
                String status = node.status == null ? "" : node.status;
                String statusLabel = status.isEmpty() ? null : Labels.of(GraphActivity.this, status);
                return Ui.compactPickerRow(
                        GraphActivity.this,
                        node.title == null || node.title.isEmpty() ? node.uid : node.title,
                        node.uid,
                        statusLabel,
                        Ui.typeColor(GraphActivity.this, node.type),
                        Ui.statusColor(GraphActivity.this, status),
                        Ui.statusSoft(GraphActivity.this, status),
                        false,
                        false,
                        true);
            }
        };
        list.setAdapter(adapter);
        Runnable search =
                () -> {
                    String q = input.getText().toString().trim().toLowerCase(Locale.ROOT);
                    matches.clear();
                    for (GraphModel.Node node : pool)
                        if (node.searchable.contains(q)
                                && !(linking && node.uid.equals(linkSource))) {
                            matches.add(node);
                        }
                    adapter.notifyDataSetChanged();
                };
        input.addTextChangedListener(
                new TextWatcher() {
                    public void beforeTextChanged(
                            CharSequence s, int start, int count, int after) {}

                    public void onTextChanged(CharSequence s, int start, int before, int count) {
                        search.run();
                    }

                    public void afterTextChanged(Editable s) {}
                });
        search.run();
        WorkspaceSheet dialog = new WorkspaceSheet(this, linking ? R.string.graph_link : R.string.graph_find);
        dialog.body.addView(form);
        list.setOnItemClickListener(
                (p, v, i, id) -> {
                    GraphModel.Node n = matches.get(i);
                    dialog.dismiss();
                    if (linking) link(linkSource, n.uid);
                    else {
                        select(n);
                        if (usesSharedGraph()) force.locate(n.uid);
                        else surface.select(n.uid, true);
                    }
                });
        dialog.show();
    }

    @Override
    public void menu(GraphModel.Node n) {
        if (n == null) return;
        List<ActionSheet.Item> extraTop = new ArrayList<>();
        extraTop.add(ActionSheet.Item.of("neighbors", getString(R.string.graph_neighbors),
                R.drawable.ic_web_branch, 0, () -> neighbors(n)));
        if (!session.isReadOnly()) {
            extraTop.add(ActionSheet.Item.of("link", getString(R.string.graph_link),
                    R.drawable.ic_web_plus, 0, () -> {
                        linkSource = n.uid;
                        find(true);
                    }));
            extraTop.add(ActionSheet.Item.of("rename", getString(R.string.graph_rename),
                    R.drawable.ic_web_edit, 0, () -> rename(n)));
        }
        NodeMenu.show(this, frame, n.record, true, extraTop);
    }

    private void neighbors(GraphModel.Node n) {
        List<String> labels = new ArrayList<>();
        List<GraphModel.Node> others = new ArrayList<>();
        for (GraphModel.Edge e : graph.edges) {
            boolean out = e.source == n;
            if (out || e.target == n) {
                GraphModel.Node other = out ? e.target : e.source;
                others.add(other);
                labels.add(
                        (out ? "→ " : "← ")
                                + Labels.of(this, e.kind)
                                + " · "
                                + other.uid
                                + " · "
                                + other.title);
            }
        }
        ActionSheet.pick(
                this,
                getString(R.string.graph_neighbors) + " · " + n.uid,
                labels.toArray(new String[0]),
                i -> open(others.get(i)));
    }

    private void link(String source, String target) {
        call(
                () ->
                        api.get("/api/bootstrap")
                                .getJSONObject("vocabulary")
                                .getJSONArray("relations"),
                items -> {
                    List<String> keys = new ArrayList<>(), names = new ArrayList<>();
                    for (int i = 0; i < items.length(); i++) {
                        JSONObject rec = items.optJSONObject(i);
                        if (rec != null) {
                            String key = rec.optString("id");
                            keys.add(key);
                            names.add(Labels.of(this, key));
                        }
                    }
                    ActionSheet.pick(
                            this,
                            getString(R.string.node_relation, source, target),
                            names.toArray(new String[0]),
                            i ->
                                    call(
                                            () ->
                                                    api.post(
                                                            "/api/links",
                                                            new JSONObject()
                                                                    .put("source", source)
                                                                    .put("target", target)
                                                                    .put("relation", keys.get(i))),
                                            done -> reload()));
                });
    }

    private void rename(GraphModel.Node n) {
        EditText input = Ui.input(this, n.title, InputType.TYPE_CLASS_TEXT);
        input.setText(n.title);
        input.selectAll();
        new ArkDialogs.Platform(this)
                .setTitle(R.string.graph_rename)
                .setView(input)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        R.string.graph_apply,
                        (d, i) -> {
                            String title = input.getText().toString().trim();
                            if (!title.isEmpty() && !title.equals(n.title))
                                call(
                                        () ->
                                                api.patch(
                                                        "/api/units/" + ArkClient.enc(n.uid),
                                                        new JSONObject().put("title", title)),
                                        done -> reload());
                        })
                .show();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        if (surface == null) return;
        out.putString("forceCamera", forceCamera);
        out.putString("mode", mode.name());
        out.putString("selected", selected);
        out.putString("query", query);
        out.putString("type", type);
        out.putString("status", status);
        out.putString("relation", relation);
        out.putString("direction", direction.name());
        out.putString("linkSource", linkSource);
        if (scene != null && !usesSharedGraph()) out.putBundle("camera", surface.camera());
        else if (savedCamera != null) out.putBundle("camera", savedCamera);
    }

    @Override
    protected void onPause() {
        super.onPause();
        if (force != null) force.onPause();
        if (surface == null) return;
        SharedPreferences.Editor editor =
                prefs.edit()
                        .putString("mode", mode.name())
                        .putString("selected", selected)
                        .putString("query", query)
                        .putString("type", type)
                        .putString("status", status)
                        .putString("relation", relation)
                        .putString("direction", direction.name());
        if (forceCamera != null) editor.putString("forceCamera", forceCamera);
        if (scene != null && !usesSharedGraph()) {
            Bundle c = surface.camera();
            for (String k : new String[] {"cx", "cy", "zoom"}) editor.putFloat(k, c.getFloat(k));
        }
        editor.apply();
    }
    @Override protected void onDestroy() {
        if (force != null) force.release();
        super.onDestroy();
    }

}
