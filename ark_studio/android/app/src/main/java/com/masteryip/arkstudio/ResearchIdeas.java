/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

final class ResearchIdeas {
    private ResearchIdeas() {}

    static void sort(ResearchActivity a) {
        String[] orders = {"updated", "importance", "created", "title"};
        String[] labels = a.getResources().getStringArray(R.array.idea_order_labels);
        int selected = Math.max(0, Arrays.asList(orders).indexOf(a.ideaSort));
        Button sort = Ui.button(a, a.getString(R.string.ri_sort, labels[selected]), false, false);
        sort.setOnClickListener(v -> ActionSheet.choose(a, null, labels, selected, index -> {
            a.ideaSort = orders[index];
            a.offset = 0;
            a.reload();
        }));
        a.content.addView(sort, Ui.lp(Ui.WRAP, Ui.WRAP));
    }

    static void card(ResearchActivity a, JSONObject idea) {
        LinearLayout card = Ui.card(a), meta = Ui.row(a);
        card.addView(meta);
        meta.addView(Ui.chip(a, Labels.of(a, "idea"), Ui.warn(a), Ui.warnSoft(a)));
        meta.addView(Ui.small(a, idea.optString("uid")), Ui.lp(0, Ui.WRAP, 1));
        String status = idea.optString("status");
        meta.addView(Ui.chip(a, Labels.of(a, status), Ui.statusColor(a, status), Ui.statusSoft(a, status)));
        String priority = idea.optString("importance").toUpperCase(Locale.ROOT);
        if (!priority.isEmpty()) meta.addView(Ui.chip(a, priority, Ui.color(a, R.color.ark_link), Ui.accentSoft(a)));
        card.addView(Ui.label(a, idea.optString("title"), 16, Ui.text(a), true));
        String excerpt = idea.optString("excerpt");
        if (!excerpt.isEmpty()) {
            TextView body = Ui.body(a, excerpt);
            body.setMaxLines(3);
            body.setEllipsize(android.text.TextUtils.TruncateAt.END);
            card.addView(body);
        }
        JSONArray tags = idea.optJSONArray("tags");
        List<String> shown = new ArrayList<>();
        for (int i = 0; tags != null && i < tags.length(); i++) {
            String tag = tags.optString(i);
            if (!tag.startsWith("type:") && !tag.startsWith("status:") && !tag.startsWith("importance:"))
                shown.add(tag);
        }
        if (!shown.isEmpty()) card.addView(Ui.small(a, android.text.TextUtils.join("  ·  ", shown)));
        String assignee = idea.optString("assignee"), age = Fmt.ago(a, idea.optString("updated_at"));
        card.addView(Ui.small(a, assignee.isEmpty() ? age : assignee + "  ·  " + age));
        Ui.clickable(card, v -> a.unit(idea));
        NodeMenu.attach(a, card, idea);
        a.content.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
    }

    static void extract(ResearchActivity a) {
        EditText draft = Ui.multiline(a, a.getString(R.string.field_body));
        AlertDialog d =
                new ArkDialogs.Platform(a)
                        .setTitle(R.string.ri_extract)
                        .setView(draft)
                        .setNegativeButton(android.R.string.cancel, null)
                        .setPositiveButton(R.string.ri_extract, null)
                        .show();
        d.getButton(-1)
                .setOnClickListener(
                        v -> {
                            String value = draft.getText().toString().trim();
                            if (value.isEmpty()) {
                                draft.setError(a.getString(R.string.required));
                                return;
                            }
                            d.getButton(-1).setEnabled(false);
                            Async.run(
                                    a,
                                    () ->
                                            a.api.post(
                                                    "/api/assistant/extract",
                                                    new JSONObject().put("text", value)),
                                    res -> {
                                        d.dismiss();
                                        a.reload();
                                        List<JSONObject> created =
                                                rows(res.optJSONArray("created"));
                                        if (!created.isEmpty()) a.unit(created.get(0));
                                        else a.toast(a.getString(R.string.node_no_results));
                                    },
                                    e -> {
                                        d.getButton(-1).setEnabled(true);
                                        a.toastError(e);
                                    });
                        });
    }

    static void checks(BaseActivity a) {
        a.call(
                com.masteryip.arkstudio.ui.Async.get(a.api, "/api/assistant/insights"),
                res -> {
                    LinearLayout list = Ui.card(a);
                    ScrollView scroller = new ScrollView(a);
                    scroller.addView(list);
                    AlertDialog dialog =
                            new ArkDialogs.Platform(a)
                                    .setTitle(R.string.ri_checks)
                                    .setView(scroller)
                                    .setPositiveButton(android.R.string.ok, null)
                                    .create();
                    List<JSONObject> items = rows(res.optJSONArray("insights"));
                    if (items.isEmpty())
                        list.addView(Ui.small(a, a.getString(R.string.ri_no_checks)));
                    for (JSONObject item : items) {
                        list.addView(Ui.heading(a, text(item, "title")));
                        list.addView(Ui.body(a, text(item, "detail")));
                        JSONArray ids = item.optJSONArray("unit_ids");
                        if (ids != null && ids.length() > 0) {
                            Button open = Ui.button(a, a.getString(R.string.open), false, false);
                            list.addView(open);
                            open.setOnClickListener(
                                    v -> {
                                        dialog.dismiss();
                                        a.startActivity(NodeActivity.intent(a, ids.optString(0)));
                                    });
                        }
                        JSONArray ops = item.optJSONArray("ops");
                        if (!a.session.isReadOnly() && ops != null && ops.length() > 0) {
                            Button apply =
                                    Ui.button(
                                            a, a.getString(R.string.er_apply_check), false, false);
                            list.addView(apply);
                            apply.setOnClickListener(
                                    v -> {
                                        apply.setEnabled(false);
                                        Async.run(
                                                a,
                                                () ->
                                                        a.api.post(
                                                                "/api/assistant/apply",
                                                                new JSONObject()
                                                                        .put("insight", item)),
                                                done -> {
                                                    dialog.dismiss();
                                                    a.reload();
                                                    checks(a);
                                                },
                                                e -> {
                                                    apply.setEnabled(true);
                                                    a.toastError(e);
                                                });
                                    });
                        }
                    }
                    dialog.show();
                });
    }

    static void infoHub(ResearchActivity a) {
        LinearLayout form = Ui.card(a);
        EditText query = Ui.input(a, a.getString(R.string.node_search), 1);
        EditText path = Ui.input(a, a.getString(R.string.ri_path), 1);
        form.addView(path);
        form.addView(query);
        Button search = Ui.button(a, a.getString(R.string.node_search_go), false, false);
        form.addView(search);
        LinearLayout results = Ui.column(a);
        form.addView(results);
        AlertDialog dialog =
                new ArkDialogs.Platform(a)
                        .setTitle("InfoHub")
                        .setView(form)
                        .setPositiveButton(android.R.string.ok, null)
                        .create();
        Runnable load =
                () -> {
                    String source = path.getText().toString().trim(),
                            q = query.getText().toString().trim();
                    search.setEnabled(false);
                    Async.run(
                            a,
                            () -> {
                                JSONObject reply =
                                        a.api.get(
                                                "/api/infohub/graph?connected=1&limit=1000&order=activity&q="
                                                        + ArkClient.enc(q)
                                                        + "&path="
                                                        + ArkClient.enc(source));
                                GraphModel graph = new GraphModel(reply, "branch");
                                return new Hub(reply, graph);
                            },
                            hub -> {
                                if (!dialog.isShowing()) return;
                                search.setEnabled(true);
                                if (a.infoGraph != null) {
                                    a.infoGraph.release();
                                    a.infoGraph = null;
                                }
                                results.removeAllViews();
                                List<JSONObject> nodes = rows(hub.data.optJSONArray("nodes"));
                                if (nodes.isEmpty()) {
                                    results.addView(
                                            Ui.small(a, a.getString(R.string.node_no_results)));
                                    return;
                                }
                                Map<String, JSONObject> all = new HashMap<>();
                                for (JSONObject node : nodes) all.put(text(node, "uid"), node);
                                String actual = hub.data.optString("path", source);
                                a.infoGraph =
                                        ResearchGraph.infoHub(
                                                a,
                                                results,
                                                actual,
                                                hub.graph,
                                                n -> preview(a, actual, all.get(n.uid)));
                                ListView list = new ListView(a);
                                Ui.styleCompactListView(a, list);
                                list.setAdapter(
                                        new ArrayAdapter<JSONObject>(a, 0, nodes) {
                                            @Override
                                            public android.view.View getView(int position, android.view.View convertView, android.view.ViewGroup parent) {
                                                JSONObject node = getItem(position);
                                                String title = node == null ? "" : text(node, "title");
                                                String uid = node == null ? "" : text(node, "uid");
                                                String type = node == null ? "" : text(node, "type");
                                                return Ui.compactPickerRow(
                                                        a,
                                                        title.isEmpty() ? uid : title,
                                                        uid.isEmpty() || uid.equals(title) ? null : uid,
                                                        null,
                                                        Ui.typeColor(a, type),
                                                        0,
                                                        0,
                                                        false,
                                                        false,
                                                        true);
                                            }
                                        });
                                list.setOnItemClickListener(
                                        (p, v, i, id) -> preview(a, actual, nodes.get(i)));
                                results.addView(list, Ui.lp(Ui.MATCH, Ui.dp(a, 160)));
                            },
                            e -> {
                                if (!dialog.isShowing()) return;
                                search.setEnabled(true);
                                if (a.infoGraph != null) {
                                    a.infoGraph.release();
                                    a.infoGraph = null;
                                }
                                results.removeAllViews();
                                results.addView(Ui.body(a, e.getMessage()));
                            });
                };
        dialog.setOnDismissListener(
                ignored -> {
                    if (a.infoGraph != null) {
                        a.infoGraph.release();
                        a.infoGraph = null;
                    }
                });
        dialog.show();
        search.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(load));
        load.run();
    }

    private static final class Hub {
        final JSONObject data;
        final GraphModel graph;

        Hub(JSONObject data, GraphModel graph) {
            this.data = data;
            this.graph = graph;
        }
    }

    private static void preview(ResearchActivity a, String path, JSONObject node) {
        if (node == null) return;
        AlertDialog.Builder dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(text(node, "title"))
                        .setMessage(text(node, "kind") + "\n" + text(node, "summary"))
                        .setNegativeButton(android.R.string.cancel, null);
        if (!a.session.isReadOnly())
            dialog.setPositiveButton(
                    R.string.ri_import,
                    (d, w) ->
                            a.call(
                                    () ->
                                            a.api.post(
                                                    "/api/infohub/import",
                                                    new JSONObject()
                                                            .put("path", path)
                                                            .put("key", text(node, "uid"))
                                                            .put("as_idea", 1)),
                                    answer -> {
                                        JSONObject unit = answer.optJSONObject("unit");
                                        a.reload();
                                        if (unit != null) a.unit(unit);
                                    }));
        dialog.show();
    }
}
