/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.text.InputType;
import android.view.Gravity;
import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.ResearchTreeLayout;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

/**
 * Research routes use the same topic membership, line and review APIs as the mobile Web workspace.
 */
public final class ResearchActivity extends BaseActivity {
    static final int PAGE = 40;
    static final String[] STAGES = {"story", "related", "method", "experiment"};
    static final int[] STAGE_LABELS = {
        R.string.rs_story, R.string.rs_related, R.string.rs_method, R.string.rs_experiment
    };
    String page, ref = "", view = "graph", query = "", historyKind = "";
    boolean exact, ideaList, topicBodyOpen = true;
    String ideaSort = "updated";
    LinearLayout topicSearchRow;
    final android.os.Handler keywordHandler =
            new android.os.Handler(android.os.Looper.getMainLooper());
    final Runnable updateKeyword =
            () -> {
                offset = 0;
                paint();
            };
    ResearchGraph topicGraph, infoGraph;
    RoadmapPanel roadmapPanel;
    boolean roadmapForceRefresh;
    JSONObject graphSettings, graphVocabulary;

    @Override
    protected void onDestroy() {
        keywordHandler.removeCallbacks(updateKeyword);
        if (topicGraph != null) topicGraph.release();
        if (infoGraph != null) infoGraph.release();
        if (roadmapPanel != null) {
            roadmapPanel.release();
            roadmapPanel = null;
        }
        super.onDestroy();
    }

    int offset, generation, restoreY;
    final Set<String> folded = new HashSet<>();
    final LinkedHashSet<String> picked = new LinkedHashSet<>();
    JSONObject detail = new JSONObject(),
            branches = new JSONObject(),
            data = new JSONObject(),
            notices = new JSONObject();
    JSONArray topics = new JSONArray();

    boolean showMemberBody, showMemberInfo;
    GraphModel.Mode graphMode = GraphModel.Mode.FORCE;

    public static Intent intent(Context c, String route) {
        return new Intent(c, ResearchActivity.class).putExtra("route", route);
    }

    public static Intent topic(Context c, String ref) {
        return intent(c, "#/research/topic/" + Uri.encode(ref));
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        android.content.SharedPreferences display =
                getSharedPreferences("research-document", MODE_PRIVATE);
        showMemberBody = display.getBoolean("showMemberBody", false);
        showMemberInfo = display.getBoolean("showMemberInfo", true);
        if (!ready()) return;
        String route = getIntent().getStringExtra("route");
        String path = (route == null ? "" : route).split("\\?", 2)[0].replaceFirst("^#?/?", "");
        String[] parts = path.split("/", 3);
        String destination =
                parts.length < 2 ? ("ideas".equals(path) ? "idea" : "topic") : parts[1];
        page = Arrays.asList(STAGES).contains(destination) ? destination : "topic";
        if ("idea".equals(destination) || "ideas".equals(destination)) page = "idea";
        if ("lines".equals(destination)) page = "lines";
        if (route != null && route.contains("?")) {
            Uri options = Uri.parse("ark://workspace/?" + route.substring(route.indexOf('?') + 1));
            exact =
                    "1".equals(options.getQueryParameter("exact"))
                            || "true".equals(options.getQueryParameter("exact"));
            String initialView = options.getQueryParameter("view");
            if (Arrays.asList("graph", "document", "timeline", "roadmap").contains(initialView))
                view = initialView;
        }
        if ("review".equals(destination))
            page = parts.length > 2 && "history".equals(parts[2]) ? "history" : "review";
        if ("topic".equals(page) && parts.length > 2) ref = Uri.decode(parts[2]);
        if (state != null) {
            page = state.getString("page", page);
            ref = state.getString("ref", ref);
            query = state.getString("query", "");
            view = state.getString("view", view);
            ideaList = state.getBoolean("ideaList");
            ideaSort = state.getString("ideaSort", "updated");
            showMemberBody = state.getBoolean("showMemberBody", showMemberBody);
            showMemberInfo = state.getBoolean("showMemberInfo", showMemberInfo);
            graphMode =
                    GraphModel.Mode.valueOf(
                            state.getString("graphMode", GraphModel.Mode.FORCE.name()));
            exact = state.getBoolean("exact");
            offset = state.getInt("offset");
            restoreY = state.getInt("y");
            historyKind = state.getString("kind", "");
            if (state.getStringArrayList("picked") != null)
                picked.addAll(state.getStringArrayList("picked"));
            if (state.getStringArrayList("folded") != null)
                folded.addAll(state.getStringArrayList("folded"));
        }
        buildWorkspaceFrame(
                getString(R.string.shell_research), MobileWorkspaceBar.Workspace.RESEARCH);
        if (isWorkspaceFrame() && ref.isEmpty()) {
            getOnBackPressedDispatcher().addCallback(this, new androidx.activity.OnBackPressedCallback(true) {
                @Override
                public void handleOnBackPressed() {
                    handleBackToServerList();
                }
            });
        }
        setSubtitle(session.projectName);
        setWorkspaceTabs(
                new int[] {
                    R.string.count_ideas,
                    R.string.shell_topics,
                    R.string.rs_lines,
                    R.string.review_title
                },
                isReview()
                        ? 3
                        : page.equals("idea")
                                ? 0
                                : page.equals("lines") || ref.contains(":") ? 2 : 1,
                i -> open(new String[] {"idea", "topic", "lines", "review"}[i]));
    }

    boolean isReview() {
        return page.equals("review") || page.equals("history");
    }

    void open(String page) {
        startActivity(intent(this, "#/research/" + page));
    }

    void openRef(String reference) {
        startActivity(topic(this, reference));
    }

    @Override
    protected String workspaceWebRoute() {
        return "#/research/"
                + (ref.isEmpty()
                        ? page.equals("history") ? "review/history" : page
                        : "topic/" + Uri.encode(ref) + (exact ? "?exact=1" : ""));
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putString("page", page);
        out.putString("ref", ref);
        out.putString("view", view);
        out.putBoolean("ideaList", ideaList);
        out.putString("ideaSort", ideaSort);
        out.putBoolean("showMemberBody", showMemberBody);
        out.putBoolean("showMemberInfo", showMemberInfo);
        out.putString("graphMode", graphMode.name());
        out.putString("query", query);
        out.putString("kind", historyKind);
        out.putBoolean("exact", exact);
        out.putInt("offset", offset);
        out.putInt("y", scroll == null ? 0 : scroll.getScrollY());
        out.putStringArrayList("picked", new ArrayList<>(picked));
        out.putStringArrayList("folded", new ArrayList<>(folded));
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (ready()) reload();
    }

    @Override
    protected void reload() {
        final int request = ++generation;
        roadmapForceRefresh = "roadmap".equals(view);
        String destination = page, requestedRef = ref, needle = query;
        int from = offset;
        boolean only = exact;
        boolean listIdeas = ideaList;
        String order = ideaSort;
        if (scroll != null && scroll.getScrollY() > 0) restoreY = scroll.getScrollY();
        Async.run(
                this,
                () -> {
                    JSONObject result = new JSONObject();
                    if (("idea".equals(destination)
                                    || "topic".equals(destination)
                                    || !requestedRef.isEmpty()
                                    || Arrays.asList(STAGES).contains(destination))
                            && graphSettings == null) {
                        try {
                            JSONObject boot = api.get("/api/bootstrap");
                            JSONObject manifest = boot.optJSONObject("manifest");
                            if (manifest != null)
                                result.put("graphSettings", manifest.optJSONObject("settings"));
                            result.put("graphVocabulary", boot.optJSONObject("vocabulary"));
                        } catch (com.masteryip.arkstudio.api.ApiException e) {
                            if (e.isSignedOut()) throw e;
                        }
                    }
                    switch (destination) {
                        case "idea":
                            if (!listIdeas)
                                return result.put("data", api.get("/api/graph?types=idea&limit=400&q=" + ArkClient.enc(needle)));
                            return result.put(
                                    "data",
                                    api.get(
                                            "/api/units?types=idea&slim=1&facets=0&sort=" + ArkClient.enc(order) + "&limit="
                                                    + PAGE
                                                    + "&offset="
                                                    + from
                                                    + "&q="
                                                    + ArkClient.enc(needle)));
                        case "review":
                            return result.put("data", api.get("/api/bootstrap"));
                        case "history":
                            return result.put(
                                            "data",
                                            api.get(
                                                    "/api/units?tags=needs%3Aaccepted&tags=needs%3Asent-back&tags=needs%3Adecided&tags=needs%3Adismissed&sort=outcome&slim=1&limit=500"))
                                    .put("notices", api.get("/api/needs/history"));
                        default:
                            JSONObject topicsResponse = api.get("/api/topics");
                            result.put("topics", topicsResponse.optJSONArray("items"))
                                    .put("branches", api.get("/api/project/branches"));
                            String key = requestedRef;
                            if (key.isEmpty() && "topic".equals(destination)) {
                                String last =
                                        getSharedPreferences("topic-workspace", MODE_PRIVATE)
                                                .getString(
                                                        session.serverUrl
                                                                + "|"
                                                                + session.user
                                                                + "|"
                                                                + session.projectId,
                                                        "");
                                for (JSONObject item : rows(topicsResponse.optJSONArray("items"))) {
                                    String uid = text(item, "uid");
                                    if (key.isEmpty() || uid.equals(last)) key = uid;
                                }
                            }
                            if (key.isEmpty() && Arrays.asList(STAGES).contains(destination)) {
                                for (JSONObject topic : rows(topicsResponse.optJSONArray("items")))
                                    if (destination.equals(topic.optString("default"))) {
                                        key = topic.optString("uid");
                                        break;
                                    }
                            }
                            if (!key.isEmpty())
                                result.put("detail", api.get(detailPath(key, only)));
                            return result;
                    }
                },
                result -> {
                    if (request != generation) return;
                    if (result.has("graphSettings"))
                        graphSettings = result.optJSONObject("graphSettings");
                    if (result.has("graphVocabulary"))
                        graphVocabulary = result.optJSONObject("graphVocabulary");
                    if (result.has("topics")) topics = result.optJSONArray("topics");
                    if (result.has("branches")) branches = result.optJSONObject("branches");
                    detail = result.optJSONObject("detail");
                    if (detail != null && "topic".equals(page)) {
                        JSONObject item = detail.optJSONObject("topic");
                        if (item != null) {
                            ref = text(item, "uid");
                            if (!item.optBoolean("virtual"))
                                getSharedPreferences("topic-workspace", MODE_PRIVATE)
                                        .edit()
                                        .putString(
                                                session.serverUrl
                                                        + "|"
                                                        + session.user
                                                        + "|"
                                                        + session.projectId,
                                                ref)
                                        .apply();
                        }
                    }
                    data = result.optJSONObject("data");
                    notices = result.optJSONObject("notices");
                    paint();
                    doneRefreshing();
                    int y = restoreY;
                    restoreY = 0;
                    scroll.post(
                            () -> {
                                if (request == generation) scroll.scrollTo(0, y);
                            });
                },
                e -> {
                    if (request == generation) {
                        if (topicGraph != null) {
                            topicGraph.release();
                            topicGraph = null;
                        }
                        showError(e);
                    }
                });
    }

    void paint() {
        if (topicGraph != null) {
            topicGraph.release();
            topicGraph = null;
        }
        if (roadmapPanel != null) roadmapPanel.setVisibility(android.view.View.GONE);
        boolean topicArea = detail != null && detail.optJSONObject("topic") != null;
        if (topicArea && topicSearchRow != null && topicSearchRow.getParent() == content) {
            while (content.getChildCount() > 1) content.removeViewAt(1);
        } else content.removeAllViews();
        if (isReview()) {
            ResearchReviews.render(this);
            return;
        }
        if (page.equals("idea")) {
            ideas();
            return;
        }
        if (topicArea) {
            TopicWorkspace.search(this);
            ResearchDetail.render(this);
            return;
        }
        if (page.equals("lines")) {
            TopicWorkspace.lines(this);
            return;
        }
        if (ref.isEmpty()) {
            LinearLayout nav = strip();
            choice(nav, R.string.shell_topics, page.equals("topic"), () -> open("topic"));
            choice(nav, R.string.rs_lines, page.equals("lines"), () -> open("lines"));
            for (int i = 0; i < STAGES.length; i++) {
                String stage = STAGES[i];
                choice(nav, STAGE_LABELS[i], page.equals(stage), () -> open(stage));
            }
        }
        if (detail != null) {
            ResearchDetail.render(this);
            return;
        }
        if (!page.equals("lines") && !page.equals("topic")) {
            content.addView(Ui.small(this, getString(R.string.rs_no_stage)));
            return;
        }
        boolean lines = page.equals("lines");
        LinearLayout title = Ui.row(this);
        title.addView(
                Ui.heading(this, getString(lines ? R.string.rs_lines : R.string.shell_topics)),
                Ui.lp(0, Ui.WRAP, 1));
        if (!lines && !session.isReadOnly())
            button(title, R.string.rs_new_topic, () -> create("topic"));
        if (lines && !picked.isEmpty())
            button(
                    title,
                    getString(R.string.rs_combine, picked.size()),
                    () -> openRef(android.text.TextUtils.join(" ", picked)));
        content.addView(title);
        search();
        List<Row> tree = lines ? lineTree(branches) : topicTree(topics);
        int[] treeDepths = new int[tree.size()];
        for (int i = 0; i < tree.size(); i++) treeDepths[i] = tree.get(i).depth;
        int[] treeDesc = ResearchTreeLayout.computeDescendantCounts(treeDepths);
        int[] treeDirect = ResearchTreeLayout.computeDirectChildCounts(treeDepths);
        boolean searching = !query.isEmpty();
        List<Row> visible = new ArrayList<>();
        List<ResearchTreeLayout.VisibleInput> visInputs = new ArrayList<>();
        int hiddenDepth = Integer.MAX_VALUE;
        for (int i = 0; i < tree.size(); i++) {
            Row row = tree.get(i);
            if (row.depth <= hiddenDepth) hiddenDepth = Integer.MAX_VALUE;
            if (searching) {
                if (!(row.key + " " + row.label)
                        .toLowerCase(Locale.ROOT)
                        .contains(query.toLowerCase(Locale.ROOT))) continue;
            } else if (row.depth > hiddenDepth) continue;
            boolean isFolded = row.children && folded.contains(row.key);
            visible.add(row);
            visInputs.add(new ResearchTreeLayout.VisibleInput(i, row.depth, row.children, isFolded));
            if (isFolded) hiddenDepth = row.depth;
        }
        List<ResearchTreeLayout.RowSpec> specs =
                ResearchTreeLayout.buildVisibleSpecs(visInputs, treeDesc, treeDirect, searching);
        clamp(visible.size());
        for (int i = offset; i < Math.min(visible.size(), offset + PAGE); i++) {
            Row row = visible.get(i);
            ResearchTreeLayout.RowSpec spec = specs.get(i);
            if (spec.isGroupStart && i > offset) {
                content.addView(Ui.divider(this), Ui.margins(this, Ui.MATCH, Ui.dp(this, 1), 0, 2, 0, 2));
            }
            boolean active = picked.contains(row.key) || row.key.equals(ref);
            LinearLayout item = Ui.row(this);
            item.setGravity(Gravity.CENTER_VERTICAL);
            item.setMinimumHeight(Ui.dp(this, ResearchTreeLayout.minRowHeightDp(spec.visualDepth)));
            Runnable onFold =
                    spec.hasChildren
                            ? () -> {
                                if (!folded.remove(row.key)) folded.add(row.key);
                                paint();
                            }
                            : null;
            ResearchTreeGuideView guide =
                    new ResearchTreeGuideView(
                            this, spec, active, onFold, getString(R.string.rs_toggle, row.label));
            item.addView(guide, Ui.lp(guide.railWidthPx(), Ui.MATCH));
            LinearLayout label = Ui.column(this);
            label.setGravity(Gravity.CENTER_VERTICAL);
            int vPad = Ui.dp(this, ResearchTreeLayout.verticalPaddingDp(spec.visualDepth));
            label.setPadding(Ui.dp(this, 4), vPad, Ui.dp(this, 4), vPad);
            String displayLabel = searching && lines ? row.key.replaceFirst("^[^:]+:", "") : row.label;
            int titleColor = ResearchTreeGuideView.titleColor(this, spec.visualDepth, active);
            TextView titleTv =
                    Ui.oneLine(
                            Ui.label(
                                    this,
                                    displayLabel,
                                    ResearchTreeLayout.titleSizeSp(spec.visualDepth),
                                    titleColor,
                                    active));
            if (!active && ResearchTreeLayout.isTitleMediumWeight(spec.visualDepth)) {
                titleTv.setTypeface(Ui.medium(this));
            }
            label.addView(titleTv);
            if (lines || row.data != null || spec.descendantCount > 0) {
                StringBuilder metaBuf = new StringBuilder();
                if (lines && spec.descendantCount > 0) {
                    metaBuf.append(getString(R.string.rs_sublines_n, spec.descendantCount));
                }
                if (lines) {
                    int count = lineMemberCount(row, branches);
                    String meta = Labels.of(this, lineStatus(row, branches));
                    String ago = com.masteryip.arkstudio.ui.Fmt.ago(this, lineLastActivity(row, branches));
                    if (metaBuf.length() > 0) metaBuf.append("  ·  ");
                    metaBuf.append(getString(R.string.rs_members_n, count));
                    if (!meta.isEmpty()) metaBuf.append("  ·  ").append(meta);
                    if (!ago.isEmpty()) metaBuf.append("  ·  ").append(ago);
                } else if (row.data != null) {
                    int count = row.data.optInt("member_count");
                    String meta = row.key;
                    String ago = com.masteryip.arkstudio.ui.Fmt.updatedAgo(this, row.data);
                    if (metaBuf.length() > 0) metaBuf.append("  ·  ");
                    metaBuf.append(getString(R.string.rs_members_n, count));
                    if (!meta.isEmpty()) metaBuf.append("  ·  ").append(meta);
                    if (!ago.isEmpty()) metaBuf.append("  ·  ").append(ago);
                }
                label.addView(Ui.oneLine(Ui.small(this, metaBuf.toString())));
            }
            Ui.clickable(label, v -> openRef(row.key));
            if (lines) {
                String lineName = row.data != null && !text(row.data, "name").isEmpty()
                        ? text(row.data, "name") : row.key;
                LineMenu.attach(this, label, lineName, row.key, () -> openRef(row.key), null);
            } else if (row.data != null) {
                NodeMenu.attach(this, label, row.data);
            }
            item.addView(label, Ui.lp(0, Ui.WRAP, 1));
            if (lines) {
                CheckBox pick = new CheckBox(this);
                pick.setContentDescription(getString(R.string.rs_select_line, row.key));
                pick.setChecked(picked.contains(row.key));
                pick.setOnCheckedChangeListener(
                        (b, on) -> {
                            if (on) picked.add(row.key);
                            else picked.remove(row.key);
                            paint();
                        });
                item.addView(pick);
            }
            content.addView(item);
        }
        paging(visible.size(), false);
    }

    void search() {
        LinearLayout search = Ui.row(this);
        EditText box = Ui.input(this, getString(R.string.node_search), InputType.TYPE_CLASS_TEXT);
        box.setSingleLine(true);
        box.setText(query);
        Runnable go =
                () -> {
                    query = box.getText().toString().trim();
                    resetScroll();
                    if (page.equals("idea")) reload();
                    else paint();
                };
        box.setOnEditorActionListener(
                (v, action, event) -> {
                    go.run();
                    return true;
                });
        search.addView(box, Ui.lp(0, Ui.WRAP, 1));
        button(search, R.string.simple_search_btn, go);
        content.addView(search);
    }

    void clamp(int total) {
        if (offset >= total) offset = total == 0 ? 0 : (total - 1) / PAGE * PAGE;
    }

    void resetScroll() {
        offset = 0;
        restoreY = 0;
        scroll.scrollTo(0, 0);
    }

    void paging(int total, boolean remote) {
        if (total == 0) content.addView(Ui.small(this, getString(R.string.node_no_results)));
        if (total <= PAGE) return;
        LinearLayout nav = strip();
        for (int step : new int[] {-PAGE, PAGE}) {
            Button b =
                    button(
                            nav,
                            step < 0 ? R.string.node_previous : R.string.pdf_next_page,
                            () -> {
                                offset += step;
                                restoreY = 0;
                                scroll.scrollTo(0, 0);
                                if (remote) reload();
                                else paint();
                            });
            b.setEnabled(step < 0 ? offset > 0 : offset + PAGE < total);
        }
        nav.addView(
                Ui.small(
                        this, (offset + 1) + "–" + Math.min(total, offset + PAGE) + " / " + total));
    }

    LinearLayout strip() {
        HorizontalScrollView h = new HorizontalScrollView(this);
        h.setHorizontalScrollBarEnabled(false);
        LinearLayout bar = Ui.row(this);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        h.addView(bar);
        content.addView(h);
        return bar;
    }

    Button choice(LinearLayout bar, int text, boolean active, Runnable act) {
        Button b = Ui.segment(this, getString(text), active);
        b.setSelected(active);
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(act));
        bar.addView(b);
        return b;
    }

    Button button(LinearLayout bar, int res, Runnable act) {
        return button(bar, getString(res), act);
    }

    Button button(LinearLayout bar, String text, Runnable act) {
        Button b = Ui.button(this, text, false, false);
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(act));
        bar.addView(b);
        return b;
    }

    private void ideas() {
        LinearLayout tools = strip();
        if (!session.isReadOnly()) {
            ideaAction(tools, R.string.ri_extract_short, R.string.ri_extract, false, () -> ResearchIdeas.extract(this));
        }
        ideaAction(tools, R.string.ri_import_short, R.string.ri_import, false, () -> ResearchIdeas.infoHub(this));
        if (!session.isReadOnly())
            ideaAction(tools, R.string.rs_capture, R.string.rs_capture, true, () -> create("idea"));
        Button more = ideaAction(tools, R.string.ri_more, R.string.nav_more, false, Async.NOOP);
        more.setOnClickListener(v -> ActionSheet.with(this)
                .title(R.string.nav_more)
                .add(ActionSheet.Item.of("map", getString(R.string.web_map), 0, 0,
                        com.masteryip.arkstudio.ui.Async.start(this, GraphActivity.map(this).putExtra("type", "idea"))))
                .add(ActionSheet.Item.of("checks", getString(R.string.ri_checks), 0, 0,
                        () -> ResearchIdeas.checks(this)))
                .show());
        LinearLayout tabs = Ui.row(this);
        content.addView(tabs, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 6));
        for (boolean list : new boolean[]{false, true}) {
            Button tab = TopicWorkspace.control(this, getString(list ? R.string.pulse_var_dev_list_short : R.string.graph_map),
                    ideaList == list, () -> {
                        if (list == ideaList) return;
                        ideaList = list;
                        offset = 0;
                        reload();
                    });
            tabs.addView(tab, Ui.lp(0, Ui.WRAP, 1));
        }
        if (!ideaList) {
            if (data != null && data.has("nodes")) ResearchGraph.renderIdeas(this);
            return;
        }
        ResearchIdeas.sort(this);
        search();
        if (data == null) return;
        for (JSONObject item : rows(data.optJSONArray("items"))) ResearchIdeas.card(this, item);
        paging(data.optInt("total"), true);
    }

    private Button ideaAction(LinearLayout tools, int label, int description, boolean primary, Runnable action) {
        Button b = Ui.button(this, getString(label), primary, false);
        b.setContentDescription(getString(description));
        b.setSingleLine();
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(action));
        tools.addView(b, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
        return b;
    }

    void unit(JSONObject item) {
        String uid = text(item, "uid");
        if ("topic".equals(text(item, "type"))) openRef(uid);
        else
            startActivity(
                    "task".equals(text(item, "type"))
                            ? TaskActivity.intent(this, uid)
                            : NodeActivity.intent(this, uid));
    }

    void create(String type) {
        LinearLayout fields = Ui.card(this);
        EditText title = Ui.input(this, getString(R.string.rs_title), InputType.TYPE_CLASS_TEXT);
        EditText body = Ui.multiline(this, getString(R.string.rs_body));
        fields.addView(title);
        fields.addView(body);
        AlertDialog dialog =
                new ArkDialogs.Platform(this)
                        .setTitle(
                                type.equals("topic") ? R.string.rs_new_topic : R.string.rs_capture)
                        .setView(fields)
                        .setNegativeButton(android.R.string.cancel, null)
                        .setPositiveButton(android.R.string.ok, null)
                        .create();
        dialog.setOnShowListener(
                ignored ->
                        dialog.getButton(-1)
                                .setOnClickListener(
                                        v -> {
                                            String name = title.getText().toString().trim(),
                                                    value = body.getText().toString();
                                            if (name.isEmpty()) {
                                                title.setError(getString(R.string.rs_title));
                                                return;
                                            }
                                            dialog.getButton(-1).setEnabled(false);
                                            Async.run(
                                                    this,
                                                    Async.postKv(api, "/api/units", "type", type, "title", name, "body", value, "status", "open", "importance", "p2"),
                                                    result -> {
                                                        dialog.dismiss();
                                                        JSONObject created =
                                                                result.optJSONObject("unit");
                                                        if (created != null && "topic".equals(type))
                                                            openRef(text(created, "uid"));
                                                        else if (created != null) unit(created);
                                                        else reload();
                                                    },
                                                    Async.enableOnFail(dialog.getButton(-1), this));
                                        }));
        dialog.show();
    }

    void addMember() {
        TopicMembers.show(this);
    }
}
