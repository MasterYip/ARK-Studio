/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.view.MotionEvent;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.RoadmapScope;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

/** The topic, branch and InfoHub graph share one embedded graph and its native actions. */
final class ResearchGraph implements GraphCanvas.Listener {
    private final ResearchActivity owner;
    private final LinearLayout controls;
    private final android.widget.FrameLayout frame;
    private final TextView summary;
    private final String ref, key, query;
    private final GraphModel model;
    private final Consumer<GraphModel.Node> preview;
    private GraphModel.Mode mode;
    private GraphModel.Scene scene;
    private android.widget.Button modeButton;
    private GraphCanvas canvas;
    private ForceSurface force;
    private com.masteryip.arkstudio.ui.GraphLoadingView loadingView;
    private String selected = "", counts = "";
    private int generation;

    static void render(ResearchActivity owner, String ref) {
        String prefix =
                owner.branches == null ? "branch" : owner.branches.optString("prefix", "branch");
        owner.topicGraph =
                new ResearchGraph(
                        owner,
                        owner.content,
                        ref,
                        new GraphModel(owner.detail, prefix),
                        owner.query,
                        null);
    }

    static void renderIdeas(ResearchActivity owner) {
        owner.topicGraph = new ResearchGraph(owner, owner.content, "ideas",
                new GraphModel(owner.data, "branch"), owner.query, null);
    }

    static ResearchGraph infoHub(
            ResearchActivity owner,
            LinearLayout host,
            String path,
            GraphModel model,
            Consumer<GraphModel.Node> preview) {
        return new ResearchGraph(owner, host, path, model, "", preview);
    }

    private ResearchGraph(
            ResearchActivity owner,
            LinearLayout host,
            String ref,
            GraphModel model,
            String query,
            Consumer<GraphModel.Node> preview) {
        this.owner = owner;
        this.ref = ref;
        this.model = model;
        this.query = query;
        this.preview = preview;
        key =
                owner.session.serverUrl
                        + "|"
                        + owner.session.user
                        + "|"
                        + owner.session.projectId
                        + "|"
                        + (preview == null ? "topic:" : "infohub:")
                        + ref
                        + (preview == null ? "|" + owner.exact : "");
        mode = preview == null ? owner.graphMode : GraphModel.Mode.FORCE;
        if (mode == GraphModel.Mode.ROADMAP) mode = GraphModel.Mode.FORCE;
        HorizontalScrollView strip = new HorizontalScrollView(owner);
        strip.setHorizontalScrollBarEnabled(false);
        controls = Ui.row(owner);
        strip.addView(controls);
        host.addView(strip);
        summary = Ui.body(owner, owner.getString(R.string.graph_loading));
        host.addView(summary);
        frame = new android.widget.FrameLayout(owner);
        int height =
                preview == null
                        ? Math.max(
                                350, owner.getResources().getConfiguration().screenHeightDp - 260)
                        : 250;
        host.addView(frame, Ui.lp(Ui.MATCH, Ui.dp(owner, height)));
        draw();
    }

    private void draw() {
        clearSurface();
        scene = null;
        controls.removeAllViews();
        String[] allModes = owner.getResources().getStringArray(R.array.graph_modes);
        String[] modes = java.util.Arrays.copyOf(allModes, Math.min(allModes.length, 5));
        modeButton =
                owner.button(
                        controls,
                        modes[mode.ordinal()],
                        () ->
                                ActionSheet.choose(
                                        owner,
                                        null,
                                        modes,
                                        mode.ordinal(),
                                        i -> switchMode(GraphModel.Mode.values()[i])));
        owner.button(
                controls,
                R.string.graph_fit,
                () -> {
                    if (force != null) force.fit();
                    else if (canvas != null) canvas.fit();
                });
        owner.button(controls, R.string.graph_find, this::find);
        if (preview == null)
            owner.button(controls, R.string.rs_open_graph, com.masteryip.arkstudio.ui.Async.start(owner, fullGraph()));
        final View surface;
        boolean shared = GraphModel.webLayout(mode) != null;
        ((View) controls.getParent())
                .setVisibility(preview == null && shared ? View.GONE : View.VISIBLE);
        summary.setVisibility(preview == null && shared ? View.GONE : View.VISIBLE);
        if (shared) {
            force = new ForceSurface(owner, this::event);
            surface = force;
        } else {
            canvas = new GraphCanvas(owner, this);
            surface = canvas;
        }
        frame.addView(surface, new android.widget.FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        loadingView = new com.masteryip.arkstudio.ui.GraphLoadingView(
                owner,
                owner.getString(R.string.graph_loading),
                preview == null ? owner.getString(R.string.graph_loading_hint) : "");
        frame.addView(loadingView, new android.widget.FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        surface.setOnTouchListener(
                (v, e) -> {
                    int action = e.getActionMasked();
                    if (action == MotionEvent.ACTION_DOWN)
                        v.getParent().requestDisallowInterceptTouchEvent(true);
                    if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL)
                        v.getParent().requestDisallowInterceptTouchEvent(false);
                    return false;
                });
        final GraphModel.Mode layout = mode;
        final int ticket = ++generation;
        Async.run(
                owner,
                () ->
                        model.layout(
                                shared ? GraphModel.Mode.FORCE : layout,
                                query,
                                "",
                                "",
                                "",
                                "",
                                GraphModel.Direction.ALL,
                                !shared),
                result -> {
                    if (ticket != generation) return;
                    scene = result;
                    if (force != null) {
                        JSONObject payload =
                                ForceSurface.payload(
                                        model,
                                        result,
                                        key,
                                        selected,
                                        true,
                                        owner.graphSettings,
                                        owner.graphVocabulary);
                        try {
                            payload.put("layout", GraphModel.webLayout(mode));
                            if (preview == null && !"ideas".equals(ref)) payload.put("topic", ref);
                            if (preview != null) payload.put("readOnly", true);
                        } catch (org.json.JSONException impossible) {
                            throw new IllegalStateException(impossible);
                        }
                        force.render(payload);
                        if (result.boxes.isEmpty()) hideLoading();
                    } else {
                        canvas.scene(result, true);
                        canvas.select(selected, false);
                        hideLoading();
                    }
                    counts =
                            result.boxes.isEmpty()
                                    ? owner.getString(R.string.graph_empty)
                                    : owner.getString(
                                            R.string.graph_count,
                                            result.boxes.size(),
                                            result.links.size());
                    select(model.nodes.get(selected));
                },
                err -> {
                    if (ticket == generation) summary.setText(err.getMessage());
                });
    }

    private void hideLoading() {
        if (loadingView == null) return;
        final com.masteryip.arkstudio.ui.GraphLoadingView target = loadingView;
        loadingView = null;
        target.dismiss(() -> frame.removeView(target));
    }

    private void clearSurface() {
        ++generation;
        loadingView = null;
        if (force != null) {
            force.release();
            force = null;
        }
        frame.removeAllViews();
        canvas = null;
    }

    void release() {
        clearSurface();
    }

    private Intent fullGraph() {
        if ("idea".equals(owner.page)) return GraphActivity.map(owner).putExtra("type", "idea");
        JSONObject topic = owner.detail == null ? null : owner.detail.optJSONObject("topic");
        String scope = RoadmapScope.forTopic(
                ref, topic != null && topic.optBoolean("virtual"), owner.branches);
        return GraphActivity.topic(owner, ref, owner.exact).putExtra("roadmap_scope", scope);
    }

    private void switchMode(GraphModel.Mode next) {
        if (mode == next) return;
        mode = next;
        if (preview == null) owner.graphMode = next;
        if (force != null && GraphModel.webLayout(next) != null) {
            modeButton.setText(
                    owner.getResources().getStringArray(R.array.graph_modes)[mode.ordinal()]);
            force.setLayoutMode(GraphModel.webLayout(next));
        } else draw();
    }

    void find() {
        if (scene == null) return;
        List<SessionDialogs.Choice> entries = new ArrayList<>();
        for (GraphModel.Box box : scene.boxes) {
            GraphModel.Node n = box.node;
            entries.add(
                    new SessionDialogs.Choice(
                            n.uid + " · " + n.title,
                            () -> {
                                if (force != null) force.locate(n.uid);
                                else if (canvas != null) canvas.select(n.uid, true);
                                select(n);
                            }));
        }
        new SessionDialogs(owner).choices(R.string.graph_find, entries, true);
    }

    private void event(JSONObject event) {
        GraphModel.Node n = model.nodes.get(event.optString("uid"));
        switch (event.optString("type")) {
            case "painted": hideLoading(); return;
            case "refreshGraph": owner.reload(); return;
            case "topic": if (preview == null) owner.startActivity(ResearchActivity.topic(owner, event.optString("uid"))); return;
            case "select":
                select(n);
                if ("idea".equals(owner.page) && preview == null && n != null) open(n);
                break;
            case "history":
                if (preview == null && n != null) GraphNodeActions.history(owner, n.uid);
                break;
            case "export":
                if (preview == null) {
                    List<String> chosen = new ArrayList<>();
                    org.json.JSONArray ids = event.optJSONArray("uids");
                    for (int i = 0; ids != null && i < ids.length(); i++) {
                        String id = ids.optString(i);
                        if (scene != null && scene.byUid.containsKey(id)) chosen.add(id);
                    }
                    GraphNodeActions.export(owner, chosen, event.optInt("depth", 0));
                }
                break;
            case "open":
                open(n);
                break;
            case "menu":
                menu(n);
                break;
            case "find":
                find();
                break;
            case "layout":
                GraphModel.Mode requested = GraphModel.fromWebLayout(event.optString("layout"));
                if (requested != null) switchMode(requested);
                else if ("gantt".equals(event.optString("layout")))
                    switchMode(GraphModel.Mode.GANTT);
                break;
            case "edit":
                if (preview != null) open(n);
                else if (n != null && !owner.session.isReadOnly())
                    owner.startActivity(EditorActivity.unit(owner, n.uid));
                break;
            case "rename":
                if (n == null || preview != null || owner.session.isReadOnly()) break;
                String title = event.optString("title").trim();
                if (!title.isEmpty())
                    owner.call(Async.patchKv(owner.api, "/api/units/" + ArkClient.enc(n.uid), "title", title),
                            Links.reloadDone(owner));
                break;
            case "edge":
                GraphModel.Node other = model.nodes.get(event.optString("other"));
                if (n != null && other != null)
                    new SessionDialogs(owner)
                            .message(event.optString("relation"), n.title + " → " + other.title);
                break;
            case "error":
                summary.setText(event.optString("message"));
                break;
        }
    }

    @Override
    public void select(GraphModel.Node node) {
        selected = node == null ? "" : node.uid;
        if (canvas != null) canvas.select(selected, false);
        summary.setText(node == null ? counts : node.uid + " · " + node.title);
        summary.setOnClickListener(node == null ? null : v -> open(node));
    }

    @Override
    public void open(GraphModel.Node node) {
        if (node == null) return;
        if (preview == null) ReviewUi.openUnit(owner, node.uid, node.type);
        else preview.accept(node);
    }

    @Override
    public void menu(GraphModel.Node node) {
        if (node == null) return;
        if (preview != null) {
            ActionSheet.with(owner)
                    .pill(node.uid, Ui.muted(owner), Ui.codeBg(owner), true)
                    .title(node.title)
                    .add(ActionSheet.Item.of("open", owner.getString(R.string.graph_open),
                            R.drawable.ic_web_overview, 1, () -> open(node)))
                    .add(ActionSheet.Item.of("copy", owner.getString(R.string.ni_copy),
                            R.drawable.ic_web_copy, 2,
                            ActionSheet.copyAction(owner, "UID", node.uid, owner.getString(R.string.media_copied_ref, node.uid))))
                    .show();
            return;
        }
        List<ActionSheet.Item> extraTop = new ArrayList<>();
        extraTop.add(ActionSheet.Item.of("open_graph", owner.getString(R.string.rs_open_graph),
                R.drawable.ic_web_map, 0, com.masteryip.arkstudio.ui.Async.start(owner, fullGraph())));
        if (!owner.session.isReadOnly()) {
            extraTop.add(ActionSheet.Item.of("rename", owner.getString(R.string.graph_rename),
                    R.drawable.ic_web_edit, 0, () -> renameNode(node)));
        }
        NodeMenu.show(owner, frame, node.record, true, extraTop);
    }

    private void renameNode(GraphModel.Node node) {
        android.widget.EditText input = Ui.input(owner, node.title, android.text.InputType.TYPE_CLASS_TEXT);
        input.setText(node.title);
        input.selectAll();
        new ArkDialogs.Platform(owner)
                .setTitle(R.string.graph_rename)
                .setView(input)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.graph_apply, (d, i) -> {
                    String title = input.getText().toString().trim();
                    if (!title.isEmpty() && !title.equals(node.title)) {
                        owner.call(Async.patchKv(owner.api, "/api/units/" + ArkClient.enc(node.uid), "title", title),
                                Links.reloadDone(owner));
                    }
                }).show();
    }
}
