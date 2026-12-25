/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.text.InputType;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;

/** Project nodes, ideas, output assets, and plan topics with their actual members. */
public final class NodeBrowserActivity extends BaseActivity {
    private static final int PAGE = 60;
    static final String PICK_FOR = "pick_for";
    private String route, topic, exclude, focusUid;
    private String query = "";
    private EditText search;
    private int offset, generation;
    private boolean loadedOnce;

    public static Intent intent(Context c, String route) {
        return new Intent(c, NodeBrowserActivity.class).putExtra("route", route);
    }

    static Intent filteredMap(Context context, String metric, String label) {
        return intent(context, WebRoutes.MAP).putExtra("metric", metric).putExtra("metric_title", label);
    }

    @Override protected String workspaceWebRoute() { return route; }

    @Override
    boolean reopenActiveWorkspace() {
        return WebRoutes.MAP.equals(route) && getIntent().getBooleanExtra("graph_list", false);
    }

    private String metricQuery() {
        if (!WebRoutes.MAP.equals(route)) return "";
        String metric = getIntent().getStringExtra("metric");
        if (metric == null) return "";
        if ("homeRows".equals(metric)) {
            StringBuilder query = new StringBuilder();
            for (String key : new String[]{"statuses", "assignees"}) {
                String value = getIntent().getStringExtra(key);
                if (value != null && !value.isEmpty()) query.append("&").append(key).append("=").append(ArkClient.enc(value));
            }
            return query.toString();
        }
        switch (metric) {
            case "active": case "blocked": case "review": return "&statuses=" + metric;
            case "open": return "&statuses=inbox,open,active,review,blocked";
            case "overdue": case "late_tasks": return "&overdue=1";
            case "trend": return "&created_since=" + ArkClient.enc(java.time.Instant.now()
                    .minus(14, java.time.temporal.ChronoUnit.DAYS).toString());
            default: return "";
        }
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        route = getIntent().getStringExtra("route");
        topic = getIntent().getStringExtra("topic");
        exclude = getIntent().getStringExtra(PICK_FOR);
        focusUid = getIntent().getStringExtra("focus_uid");
        int title = WebRoutes.PLAN.equals(route) ? R.string.web_plan
                : WebRoutes.IDEAS.equals(route) ? R.string.web_ideas
                : WebRoutes.OUTPUT.equals(route) ? R.string.web_output
                : WebRoutes.MAP.equals(route) ? R.string.web_map : R.string.web_editor;
        boolean primary = exclude == null && topic == null && focusUid == null && !getIntent().hasExtra("metric_title");
        if (primary && WebRoutes.MAP.equals(route) && !getIntent().getBooleanExtra("graph_list", false)) {
            startActivity(WorkspaceMapActivity.open(this));
            finish();
            return;
        }
        boolean research = WebRoutes.IDEAS.equals(route) || WebRoutes.PLAN.equals(route);
        if (primary && (research || WebRoutes.MAP.equals(route))) {
            buildWorkspaceFrame(getString(research ? R.string.shell_research : R.string.simple_nav_map),
                    research ? MobileWorkspaceBar.Workspace.RESEARCH : MobileWorkspaceBar.Workspace.MAP);
            if (research) {
                setWorkspaceTabs(new int[]{R.string.count_ideas, R.string.shell_topics, R.string.review_title},
                        WebRoutes.IDEAS.equals(route) ? 0 : 1, index -> {
                            if (index == 2) {
                                startActivity(ResearchActivity.intent(this,"#/research/review"));
                                return;
                            }
                            String next = index == 0 ? WebRoutes.IDEAS : WebRoutes.PLAN;
                            if (!next.equals(route)) {
                                startActivity(intent(this, next));
                                finish();
                            }
                        });
            }
        } else {
            buildFrame(exclude != null ? getString(R.string.node_pick_target)
                    : getIntent().hasExtra("metric_title") ? getIntent().getStringExtra("metric_title")
                    : topic == null ? getString(title) : getIntent().getStringExtra("topic_name"), true);
            setSubtitle(session.projectName);
            if (exclude == null) addAction(getString(R.string.global_search), WorkspaceMenu.openClick(this, "#/search"));
        }
        if (primary && WebRoutes.MAP.equals(route)) {
            addAction(getString(R.string.graph_map), Async.finish(this));
        }
        if (state != null) {
            offset = state.getInt("offset");
            query = state.getString("query", "");
        }
        if (focusUid != null) {
            addAction(getString(R.string.graph_map), Async.startClick(this, GraphActivity.local(this, focusUid)));
            showLoading();
            return;
        }
        LinearLayout bar = Ui.row(this);
        int pad = Ui.dp(this, 10);
        bar.setPadding(pad, pad, pad, 0);
        search = Ui.input(this, getString(R.string.node_search), InputType.TYPE_CLASS_TEXT);
        search.setSingleLine();
        search.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        search.setText(query);
        search.setOnEditorActionListener((v, action, event) -> {
            if (action != EditorInfo.IME_ACTION_SEARCH) return false;
            submit();
            return true;
        });
        bar.addView(search, Ui.lp(0, Ui.WRAP, 1));
        Button go = Ui.button(this, getString(R.string.simple_search_btn), false, false);
        go.setOnClickListener(v -> submit());
        bar.addView(go);
        root.addView(bar, root.indexOfChild(stage));
        // Do not open the keyboard until the user taps Search.
        root.setFocusableInTouchMode(true);
        root.requestFocus();
        showLoading();
    }

    private void submit() {
        query = search.getText().toString().trim();
        offset = 0;
        InputMethodManager keyboard = (InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
        keyboard.hideSoftInputFromWindow(search.getWindowToken(), 0);
        scroll.scrollTo(0, 0);
        reload();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putString("query", query);
        out.putInt("offset", offset);
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (ready() && !isFinishing()) reload();
    }

    @Override
    protected void reload() {
        final int request = ++generation;
        if (focusUid != null) {
            loadConnections(request);
            return;
        }
        boolean plan = WebRoutes.PLAN.equals(route);
        String path;
        if (plan) {
            path = topic == null ? "/api/topics" : "/api/units/" + ArkClient.enc(topic) + "/members";
        } else {
            String types = WebRoutes.IDEAS.equals(route) ? "idea" : WebRoutes.OUTPUT.equals(route) ? "production,artifact" : "";
            if (WebRoutes.MAP.equals(route) && "homeRows".equals(getIntent().getStringExtra("metric")))
                types = getIntent().getStringExtra("types") == null ? "" : getIntent().getStringExtra("types");
            if (WebRoutes.MAP.equals(route) && "late_tasks".equals(getIntent().getStringExtra("metric"))) types = "task";
            path = "/api/units?facets=0&slim=1&sort=updated&limit=" + PAGE + "&offset=" + offset
                    + "&types=" + ArkClient.enc(types) + "&q=" + ArkClient.enc(query) + metricQuery();
        }
        final int oldY = loadedOnce ? scroll.getScrollY() : 0;
        Async.run(this, Async.get(api, path), data -> {
            if (request != generation) return;
            JSONArray rows = data.optJSONArray(plan && topic != null ? "members" : "items");
            if (rows == null) rows = new JSONArray();
            int total = data.optInt("total", rows.length());
            if (offset >= total && offset > 0 && !plan) {
                offset = total == 0 ? 0 : ((total - 1) / PAGE) * PAGE;
                reload();
                return;
            }
            content.removeAllViews();
            int count = 0;
            String needle = query.toLowerCase(Locale.ROOT);
            for (int i = 0; i < rows.length(); i++) {
                JSONObject u = rows.optJSONObject(i);
                if (u == null || u.optString("uid").isEmpty() || u.optString("uid").equals(exclude)) continue;
                if (plan && !(u.optString("uid") + " " + u.optString("title")).toLowerCase(Locale.ROOT).contains(needle)) continue;
                addRow(u, plan && topic == null, "");
                count++;
            }
            if (count == 0) content.addView(Ui.small(this, getString(R.string.node_no_results)));
            if (!plan && total > PAGE) addPager(total);
            doneRefreshing();
            loadedOnce = true;
            scroll.post(() -> { if (generation == request) scroll.scrollTo(0, oldY); });
        }, error -> { if (request == generation) showError(error); });
    }

    /** The map follows one hop at a time so a phone can show full titles and link directions. */
    private void loadConnections(int request) {
        int oldY = scroll.getScrollY();
        Async.run(this, Async.get(api, "/api/units/" + ArkClient.enc(focusUid)), res -> {
            JSONObject unit = res.optJSONObject("unit");
            if (unit == null || request != generation) return;
            content.removeAllViews();
            titleView.setText(unit.optString("title", focusUid));
            setSubtitle(focusUid + " · " + session.projectName);
            Button open = Ui.button(this, getString(R.string.map_open_details), false, false);
            open.setOnClickListener(v -> openDetail(unit));
            content.addView(open);
            JSONArray out = unit.optJSONArray("links_out");
            JSONArray in = unit.optJSONArray("links_in");
            int outgoing = out == null ? 0 : out.length();
            int total = outgoing + (in == null ? 0 : in.length());
            if (offset >= total) offset = total == 0 ? 0 : ((total - 1) / PAGE) * PAGE;
            if (total == 0) content.addView(Ui.small(this, getString(R.string.node_empty_relations)));
            for (int i = offset; i < Math.min(total, offset + PAGE); i++) {
                boolean fromHere = i < outgoing;
                if (i == offset || i == outgoing) {
                    content.addView(Ui.heading(this, getString(fromHere
                            ? R.string.map_outgoing : R.string.map_incoming)));
                }
                JSONObject link = fromHere ? out.optJSONObject(i) : in.optJSONObject(i - outgoing);
                if (link == null) continue;
                JSONObject next = link.optJSONObject(fromHere ? "target" : "source");
                if (next != null && !next.optString("uid").isEmpty()) {
                    addRow(next, false, Labels.of(this, link.optString("relation")));
                }
            }
            if (total > PAGE) addPager(total);
            doneRefreshing();
            scroll.post(() -> { if (request == generation) scroll.scrollTo(0, oldY); });
        }, error -> { if (request == generation) showError(error); });
    }

    private void addPager(int total) {
        LinearLayout pager = Ui.row(this);
        pageButton(pager, R.string.node_previous, offset > 0, -PAGE);
        pageButton(pager, R.string.pdf_next_page, offset + PAGE < total, PAGE);
        content.addView(pager);
    }

    private void openDetail(JSONObject unit) {
        String uid = unit.optString("uid");
        startActivity("task".equals(unit.optString("type"))
                ? TaskActivity.intent(this, uid) : NodeActivity.intent(this, uid));
    }

    private void pageButton(LinearLayout pager, int label, boolean enabled, int step) {
        Button b = Ui.button(this, getString(label), false, false);
        b.setEnabled(enabled);
        b.setOnClickListener(v -> {
            offset += step;
            scroll.scrollTo(0, 0);
            reload();
        });
        pager.addView(b, Ui.lp(0, Ui.WRAP, 1));
    }

    private void addRow(JSONObject u, boolean openTopic, String relation) {
        String uid = u.optString("uid");
        String name = u.optString("title", uid);
        LinearLayout row = Ui.card(this);
        if (!relation.isEmpty()) row.addView(Ui.small(this, relation));
        row.addView(Ui.label(this, name, 16, Ui.text(this), true));
        String type = u.optString("type", openTopic ? "topic" : "");
        String ago = com.masteryip.arkstudio.ui.Fmt.updatedAgo(this, u);
        String metaText = uid + " · " + Labels.of(this, type) + (ago.isEmpty() ? "" : (" · " + ago));
        TextView meta = Ui.small(this, metaText);
        row.addView(meta);
        if (!u.isNull("status")) {
            row.addView(Ui.chip(this, TasksPage.statusLabel(this, u.optString("status")),
                    Ui.statusColor(this, u.optString("status")), Ui.statusSoft(this, u.optString("status"))),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        Ui.clickable(row, v -> {
            if (exclude != null) {
                setResult(RESULT_OK, new Intent().putExtra("uid", uid));
                finish();
            } else if (openTopic) {
                startActivity(intent(this, route).putExtra("topic", uid).putExtra("topic_name", name));
            } else if (WebRoutes.MAP.equals(route)) {
                startActivity(intent(this, route).putExtra("focus_uid", uid));
            } else {
                openDetail(u);
            }
        });
        if (exclude == null) NodeMenu.attach(this, row, u);
        content.addView(row);
    }
}
