/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.SeekBar;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;

/** Personal -> Graphs: General (arrows + display), Force (physics + cluster + display), Mind, Local. */
final class SettingsGraphSection {
    private static final String[] SUBTABS = {"general", "force", "mind", "local"};
    private static final int[] SUBTAB_LABELS = {
        R.string.setp_graphs_general,
        R.string.setp_graphs_force,
        R.string.setp_graphs_mind,
        R.string.setp_graphs_local
    };
    private static final String[] PHYS_KEYS = {"repulsion", "distance", "gravity", "damping"};
    private static final double[] PHYS_MAX = {16000, 320, 0.02, 1.0};
    private static final double[] PHYS_DEFAULT = {3286.064, 0, 0.011506123058542407, 0.30};
    private static final int[] PHYS_LABELS = {
        R.string.web_settings_repulsion,
        R.string.web_settings_distance,
        R.string.web_settings_gravity,
        R.string.web_settings_damping
    };
    private static final int[] PHYS_HINTS = {
        R.string.web_settings_repulsion_hint,
        R.string.web_settings_distance_hint,
        R.string.web_settings_gravity_hint,
        R.string.web_settings_damping_hint
    };
    private static final String[] CLUSTER_BY = {"type", "line", "status", "importance"};
    private static final int[] CLUSTER_BY_LABELS = {
        R.string.graph_type,
        R.string.setp_cluster_by_line,
        R.string.run_status,
        R.string.setp_cluster_by_importance
    };
    private static final String[] ARROW_HEADS = {
        "none", "triangle", "open", "stealth", "diamond", "diamond_filled", "circle", "bar"
    };
    private static final int[] ARROW_HEAD_LABELS = {
        R.string.setp_arrows_head_none,
        R.string.setp_arrows_head_triangle,
        R.string.setp_arrows_head_open,
        R.string.setp_arrows_head_stealth,
        R.string.setp_arrows_head_diamond,
        R.string.setp_arrows_head_diamond_filled,
        R.string.setp_arrows_head_circle,
        R.string.setp_arrows_head_bar
    };
    private static final String[] ARROW_PLACEMENTS = {"target", "source", "both", "none"};
    private static final int[] ARROW_PLACE_LABELS = {
        R.string.setp_arrows_place_target,
        R.string.setp_arrows_place_source,
        R.string.setp_arrows_place_both,
        R.string.setp_arrows_place_none
    };
    private static final String[] RELATIONS = {
        "part_of", "derived_from", "supports", "contradicts", "depends_on", "blocks",
        "cites", "inspires", "targets", "produces", "validates", "assigned_to",
        "runs_on", "supersedes", "uses", "relates_to", "unset"
    };
    private static final Set<String> REVERSED_DEFAULT =
            new HashSet<>(Arrays.asList("derived_from", "depends_on"));

    private final WorkspaceSettingsActivity a;
    private String activeSubtab = "general";
    private boolean relationsExpanded = false;

    SettingsGraphSection(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    void load() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject me = a.api.get("/api/me");
                    JSONObject proj = null;
                    try {
                        proj = a.api.get("/api/project/settings");
                    } catch (Exception ignored) {
                    }
                    JSONObject out = new JSONObject();
                    out.put("me", me);
                    if (proj != null) out.put("project", proj);
                    return out;
                },
                bundle -> {
                    if (current != a.generation) return;
                    renderBundle(bundle);
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    private void renderBundle(JSONObject bundle) {
        a.content.removeAllViews();
        a.settingsHeading(a.tab);
        a.doneRefreshing();

        JSONObject me = bundle.optJSONObject("me");
        JSONObject profile = me == null ? null : me.optJSONObject("profile");
        JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
        JSONObject appearance = prefs == null ? null : prefs.optJSONObject("appearance");

        JSONObject proj = bundle.optJSONObject("project");
        JSONObject projSettings = proj == null ? null : proj.optJSONObject("settings");

        // Subtab strip: General | Force | Mind | Local (single-line scrollable so narrow screens never break words)
        android.widget.HorizontalScrollView tabsScroll = new android.widget.HorizontalScrollView(a);
        tabsScroll.setHorizontalScrollBarEnabled(false);
        LinearLayout tabsRow = Ui.row(a);
        tabsRow.setPadding(0, 0, 0, Ui.dp(a, 8));
        for (int i = 0; i < SUBTABS.length; i++) {
            final String id = SUBTABS[i];
            Button btn = Ui.segment(a, a.getString(SUBTAB_LABELS[i]), id.equals(activeSubtab));
            btn.setSingleLine(true);
            btn.setPadding(Ui.dp(a, 12), Ui.dp(a, 6), Ui.dp(a, 12), Ui.dp(a, 6));
            btn.setOnClickListener(
                    v -> {
                        activeSubtab = id;
                        renderBundle(bundle);
                    });
            tabsRow.addView(btn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, i < SUBTABS.length - 1 ? 6 : 0, 0));
        }
        tabsScroll.addView(tabsRow);
        a.content.addView(tabsScroll);

        switch (activeSubtab) {
            case "force":
                renderPhysicsCard(appearance, projSettings);
                renderGraphDisplayCard("force", appearance, projSettings);
                break;
            case "mind":
                renderGraphDisplayCard("mind", appearance, projSettings);
                break;
            case "local":
                renderGraphDisplayCard("local", appearance, projSettings);
                break;
            default:
                renderArrowsCard(appearance, projSettings);
                renderGraphDisplayCard("general", appearance, projSettings);
                break;
        }

        Button open = Ui.button(a, a.getString(R.string.web_map), false, false);
        open.setOnClickListener(Async.startClick(a, WorkspaceMapActivity.open(a)));
        a.content.addView(open, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 6));
    }

    // ------------------------------------------------------------- Force Physics + Cluster

    private void renderPhysicsCard(JSONObject appearance, JSONObject projSettings) {
        JSONObject mine = appearance == null ? null : appearance.optJSONObject("graph");
        JSONObject proj = projSettings == null ? null : projSettings.optJSONObject("graph");
        boolean hasPersonal = mine != null && mine.length() > 0;
        JSONObject base = hasPersonal ? mine : proj;

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_graphs_physics_title),
                        a.getString(R.string.setp_graphs_physics_lead),
                        a.getString(
                                hasPersonal
                                        ? R.string.setp_personal_override
                                        : R.string.setp_project_default),
                        hasPersonal ? Ui.ok(a) : Ui.muted(a),
                        hasPersonal ? Ui.okSoft(a) : Ui.codeBg(a));

        boolean editable = !a.session.isReadOnly();
        double[] values = new double[PHYS_KEYS.length];
        for (int i = 0; i < PHYS_KEYS.length; i++) {
            final int index = i;
            double v =
                    base == null
                            ? PHYS_DEFAULT[i]
                            : base.optDouble(PHYS_KEYS[i], PHYS_DEFAULT[i]);
            v = Math.max(0, Math.min(PHYS_MAX[i], Double.isNaN(v) ? PHYS_DEFAULT[i] : v));
            values[i] = v;

            card.addView(Ui.label(a, a.getString(PHYS_LABELS[i]), 14, Ui.text(a), true));
            card.addView(Ui.small(a, a.getString(PHYS_HINTS[i])));
            int pct =
                    (int)
                            Math.round(
                                    100
                                            * (GraphPhysicsSettings.curve(i, v)
                                                    - GraphPhysicsSettings.curve(i, 0))
                                            / (GraphPhysicsSettings.curve(i, PHYS_MAX[i])
                                                    - GraphPhysicsSettings.curve(i, 0)));
            SeekBar slider = new SeekBar(a);
            slider.setMax(100);
            slider.setContentDescription(a.getString(PHYS_LABELS[i]));
            slider.setProgress(Math.max(0, Math.min(100, pct)));
            slider.setEnabled(editable);
            TextView readOut = Ui.small(a, formatPhysicsReadout(i, v, slider.getProgress()));
            card.addView(slider);
            card.addView(readOut);
            slider.setOnSeekBarChangeListener(
                    new SeekBar.OnSeekBarChangeListener() {
                        @Override
                        public void onProgressChanged(SeekBar bar, int p, boolean fromUser) {
                            if (!fromUser) return;
                            values[index] = GraphPhysicsSettings.raw(index, p);
                            readOut.setText(formatPhysicsReadout(index, values[index], p));
                        }

                        @Override
                        public void onStartTrackingTouch(SeekBar bar) {}

                        @Override
                        public void onStopTrackingTouch(SeekBar bar) {}
                    });
        }

        // Cluster controls
        card.addView(Ui.divider(a));
        final boolean[] clusterOn = {base != null && base.optBoolean("cluster", false)};
        final double[] attract = {base == null ? 0.35 : clamp(base.optDouble("cluster_attract", 0.35), 0, 1)};
        final double[] repel = {base == null ? 0.25 : clamp(base.optDouble("cluster_repel", 0.25), 0, 1)};
        String initBy = base == null ? "type" : base.optString("cluster_by", "type");
        if (!Arrays.asList(CLUSTER_BY).contains(initBy)) initBy = "type";
        final String[] clusterBy = {initBy};

        SettingsUi.checkRow(
                a,
                card,
                a.getString(R.string.setp_graphs_cluster),
                a.getString(R.string.setp_graphs_cluster_hint),
                clusterOn[0],
                editable,
                on -> clusterOn[0] = on);

        TextView attractLbl =
                Ui.small(
                        a,
                        a.getString(
                                R.string.setp_graphs_cluster_attract,
                                String.format(Locale.ROOT, "%.2f", attract[0])));
        card.addView(attractLbl);
        SeekBar attractBar = new SeekBar(a);
        attractBar.setMax(100);
        attractBar.setProgress((int) Math.round(attract[0] * 100));
        attractBar.setEnabled(editable);
        attractBar.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    @Override
                    public void onProgressChanged(SeekBar bar, int p, boolean fromUser) {
                        if (!fromUser) return;
                        attract[0] = p / 100.0;
                        attractLbl.setText(
                                a.getString(
                                        R.string.setp_graphs_cluster_attract,
                                        String.format(Locale.ROOT, "%.2f", attract[0])));
                    }

                    @Override
                    public void onStartTrackingTouch(SeekBar bar) {}

                    @Override
                    public void onStopTrackingTouch(SeekBar bar) {}
                });
        card.addView(attractBar);

        TextView repelLbl =
                Ui.small(
                        a,
                        a.getString(
                                R.string.setp_graphs_cluster_repel,
                                String.format(Locale.ROOT, "%.2f", repel[0])));
        card.addView(repelLbl);
        SeekBar repelBar = new SeekBar(a);
        repelBar.setMax(100);
        repelBar.setProgress((int) Math.round(repel[0] * 100));
        repelBar.setEnabled(editable);
        repelBar.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    @Override
                    public void onProgressChanged(SeekBar bar, int p, boolean fromUser) {
                        if (!fromUser) return;
                        repel[0] = p / 100.0;
                        repelLbl.setText(
                                a.getString(
                                        R.string.setp_graphs_cluster_repel,
                                        String.format(Locale.ROOT, "%.2f", repel[0])));
                    }

                    @Override
                    public void onStartTrackingTouch(SeekBar bar) {}

                    @Override
                    public void onStopTrackingTouch(SeekBar bar) {}
                });
        card.addView(repelBar);

        final TextView[] byValueRef = new TextView[1];
        LinearLayout byRow =
                SettingsUi.selectRow(
                        a,
                        card,
                        a.getString(R.string.setp_graphs_cluster_by),
                        labelForChoice(CLUSTER_BY, CLUSTER_BY_LABELS, clusterBy[0]),
                        editable,
                        () -> {
                            String[] items = new String[CLUSTER_BY_LABELS.length];
                            for (int i = 0; i < CLUSTER_BY_LABELS.length; i++) {
                                items[i] = a.getString(CLUSTER_BY_LABELS[i]);
                            }
                            ActionSheet.choose(
                                    a,
                                    R.string.setp_graphs_cluster_by,
                                    items,
                                    Arrays.asList(CLUSTER_BY).indexOf(clusterBy[0]),
                                    which -> {
                                        clusterBy[0] = CLUSTER_BY[which];
                                        if (byValueRef[0] != null)
                                            byValueRef[0].setText(items[which]);
                                    });
                        });
        if (byRow.getChildAt(0) instanceof LinearLayout
                && ((LinearLayout) byRow.getChildAt(0)).getChildCount() > 1) {
            byValueRef[0] = (TextView) ((LinearLayout) byRow.getChildAt(0)).getChildAt(1);
        }

        if (editable) {
            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 8), 0, 0);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () -> {
                        JSONObject graph = new JSONObject();
                        try {
                            for (int i = 0; i < PHYS_KEYS.length; i++) {
                                graph.put(PHYS_KEYS[i], values[i]);
                            }
                            graph.put("cluster", clusterOn[0]);
                            graph.put("cluster_attract", attract[0]);
                            graph.put("cluster_repel", repel[0]);
                            graph.put("cluster_by", clusterBy[0]);
                        } catch (JSONException ignored) {
                        }
                        saveAppearanceGroup("graph", graph);
                    });
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.web_settings_discard),
                    false,
                    false,
                    this::load);
            if (hasPersonal) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.simple_scope_reset),
                        false,
                        true,
                        () -> saveAppearanceGroup("graph", null));
            }
            card.addView(actions);
        }
    }

    private String formatPhysicsReadout(int index, double raw, int pct) {
        String val;
        if (index == 2) val = String.format(Locale.ROOT, "%.5f", raw);
        else if (index == 3) val = String.format(Locale.ROOT, "%.2f", raw);
        else val = String.valueOf(Math.round(raw));
        return val + "  (" + pct + " / 100)";
    }

    // ------------------------------------------------------------- Arrows

    private void renderArrowsCard(JSONObject appearance, JSONObject projSettings) {
        JSONObject mine = appearance == null ? null : appearance.optJSONObject("arrows");
        JSONObject proj = projSettings == null ? null : projSettings.optJSONObject("arrows");
        boolean hasPersonal = mine != null && mine.length() > 0;
        JSONObject draft = normalizeArrows(hasPersonal ? mine : proj);

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_arrows_title),
                        a.getString(R.string.setp_arrows_lead),
                        a.getString(
                                hasPersonal
                                        ? R.string.setp_personal_override
                                        : R.string.setp_project_default),
                        hasPersonal ? Ui.ok(a) : Ui.muted(a),
                        hasPersonal ? Ui.okSoft(a) : Ui.codeBg(a));

        LinearLayout body = Ui.column(a);
        card.addView(body);
        renderArrowsBody(body, draft, hasPersonal);
    }

    private void renderArrowsBody(LinearLayout body, JSONObject draft, boolean hasPersonal) {
        body.removeAllViews();
        boolean editable = !a.session.isReadOnly();
        JSONObject style = draft.optJSONObject("style");
        if (style == null) {
            style = new JSONObject();
            try {
                draft.put("style", style);
            } catch (JSONException ignored) {
            }
        }
        final JSONObject st = style;
        String head = st.optString("head", "triangle");
        String placement = st.optString("placement", "target");
        double size = clamp(st.optDouble("size", 1.0), 0.5, 2.5);

        SettingsUi.selectRow(
                a,
                body,
                a.getString(R.string.setp_arrows_head),
                labelForChoice(ARROW_HEADS, ARROW_HEAD_LABELS, head),
                editable,
                () -> {
                    String[] labels = labelsFor(ARROW_HEAD_LABELS);
                    ActionSheet.choose(
                            a,
                            R.string.setp_arrows_head,
                            labels,
                            Arrays.asList(ARROW_HEADS).indexOf(head),
                            i -> {
                                try {
                                    st.put("head", ARROW_HEADS[i]);
                                } catch (JSONException ignored) {
                                }
                                renderArrowsBody(body, draft, hasPersonal);
                            });
                });

        body.addView(Ui.divider(a));
        SettingsUi.selectRow(
                a,
                body,
                a.getString(R.string.setp_arrows_placement),
                labelForChoice(ARROW_PLACEMENTS, ARROW_PLACE_LABELS, placement),
                editable,
                () -> {
                    String[] labels = labelsFor(ARROW_PLACE_LABELS);
                    ActionSheet.choose(
                            a,
                            R.string.setp_arrows_placement,
                            labels,
                            Arrays.asList(ARROW_PLACEMENTS).indexOf(placement),
                            i -> {
                                try {
                                    st.put("placement", ARROW_PLACEMENTS[i]);
                                } catch (JSONException ignored) {
                                }
                                renderArrowsBody(body, draft, hasPersonal);
                            });
                });

        body.addView(Ui.divider(a));
        int pct = (int) Math.round(size * 100);
        TextView sizeLbl =
                Ui.label(a, a.getString(R.string.setp_arrows_size, pct), 14, Ui.text(a), false);
        sizeLbl.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 4));
        body.addView(sizeLbl);

        LinearLayout presets = Ui.row(a);
        double[] presetVals = {0.75, 1.0, 1.5};
        int[] presetLbls = {
            R.string.setp_arrows_size_small,
            R.string.setp_arrows_size_medium,
            R.string.setp_arrows_size_large
        };
        for (int i = 0; i < presetVals.length; i++) {
            final double pv = presetVals[i];
            Button b = Ui.segment(a, a.getString(presetLbls[i]), Math.abs(size - pv) < 0.01);
            b.setEnabled(editable);
            b.setOnClickListener(
                    v -> {
                        try {
                            st.put("size", pv);
                        } catch (JSONException ignored) {
                        }
                        renderArrowsBody(body, draft, hasPersonal);
                    });
            LinearLayout.LayoutParams lp = Ui.margins(a, 0, Ui.WRAP, 0, 0, i < 2 ? 4 : 0, 0);
            lp.weight = 1;
            presets.addView(b, lp);
        }
        body.addView(presets);

        SeekBar sizeBar = new SeekBar(a);
        sizeBar.setMax(40); // 0.50 .. 2.50 step 0.05
        sizeBar.setProgress((int) Math.round((size - 0.5) / 0.05));
        sizeBar.setEnabled(editable);
        sizeBar.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    @Override
                    public void onProgressChanged(SeekBar bar, int progress, boolean fromUser) {
                        if (!fromUser) return;
                        double next = 0.5 + progress * 0.05;
                        try {
                            st.put("size", next);
                        } catch (JSONException ignored) {
                        }
                        sizeLbl.setText(
                                a.getString(R.string.setp_arrows_size, (int) Math.round(next * 100)));
                    }

                    @Override
                    public void onStartTrackingTouch(SeekBar bar) {}

                    @Override
                    public void onStopTrackingTouch(SeekBar bar) {}
                });
        body.addView(sizeBar);

        SettingsUi.checkRow(
                a,
                body,
                a.getString(R.string.setp_arrows_mind_tree),
                a.getString(R.string.setp_arrows_mind_tree_hint),
                draft.optBoolean("mind_tree", false),
                editable,
                on -> {
                    try {
                        draft.put("mind_tree", on);
                    } catch (JSONException ignored) {
                    }
                });

        // Per-relation overrides expandable section
        body.addView(Ui.divider(a));
        JSONObject relations = draft.optJSONObject("relations");
        if (relations == null) {
            relations = new JSONObject();
            try {
                draft.put("relations", relations);
            } catch (JSONException ignored) {
            }
        }
        final JSONObject rels = relations;
        SettingsUi.selectRow(
                a,
                body,
                a.getString(R.string.setp_arrows_relations)
                        + " ("
                        + rels.length()
                        + "/"
                        + RELATIONS.length
                        + ")",
                relationsExpanded ? "▾" : "▸",
                true,
                () -> {
                    relationsExpanded = !relationsExpanded;
                    renderArrowsBody(body, draft, hasPersonal);
                });
        if (relationsExpanded) {
            for (String rel : RELATIONS) {
                JSONObject entry = rels.optJSONObject(rel);
                String summary = relationSummary(rel, entry);
                SettingsUi.selectRow(
                        a,
                        body,
                        Labels.of(a, rel),
                        summary,
                        editable,
                        () -> editRelationArrow(rel, rels, () -> renderArrowsBody(body, draft, hasPersonal)));
            }
        }

        if (editable) {
            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 8), 0, 0);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () -> saveAppearanceGroup("arrows", draft));
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.web_settings_discard),
                    false,
                    false,
                    this::load);
            if (hasPersonal) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.simple_scope_reset),
                        false,
                        true,
                        () -> saveAppearanceGroup("arrows", null));
            }
            body.addView(actions);
        }
    }

    private String relationSummary(String rel, JSONObject entry) {
        if (entry == null || entry.length() == 0) {
            return a.getString(R.string.setp_arrows_inherit)
                    + (REVERSED_DEFAULT.contains(rel)
                            ? " · " + a.getString(R.string.setp_arrows_reverse_on)
                            : "");
        }
        StringBuilder sb = new StringBuilder();
        if (entry.has("head"))
            sb.append(labelForChoice(ARROW_HEADS, ARROW_HEAD_LABELS, entry.optString("head")));
        if (entry.has("placement")) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(
                    labelForChoice(
                            ARROW_PLACEMENTS, ARROW_PLACE_LABELS, entry.optString("placement")));
        }
        if (entry.has("size")) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append((int) Math.round(entry.optDouble("size", 1.0) * 100)).append("%");
        }
        if (entry.has("reverse")) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(
                    a.getString(
                            entry.optBoolean("reverse")
                                    ? R.string.setp_arrows_reverse_on
                                    : R.string.setp_arrows_reverse_off));
        }
        return sb.toString();
    }

    private void editRelationArrow(String rel, JSONObject rels, Runnable onDone) {
        JSONObject existing = rels.optJSONObject(rel);
        java.util.List<SessionDialogs.Choice> choices = new java.util.ArrayList<>();
        choices.add(
                new SessionDialogs.Choice(
                        a.getString(R.string.setp_arrows_head),
                        () -> {
                            String[] labels = new String[ARROW_HEAD_LABELS.length + 1];
                            labels[0] = a.getString(R.string.setp_arrows_inherit);
                            for (int i = 0; i < ARROW_HEAD_LABELS.length; i++)
                                labels[i + 1] = a.getString(ARROW_HEAD_LABELS[i]);
                            int curHead =
                                    existing != null && existing.has("head")
                                            ? 1 + Arrays.asList(ARROW_HEADS).indexOf(existing.optString("head"))
                                            : 0;
                            ActionSheet.choose(
                                    a,
                                    R.string.setp_arrows_head,
                                    labels,
                                    curHead,
                                    idx -> {
                                        updateRelField(
                                                rels,
                                                rel,
                                                "head",
                                                idx == 0 ? null : ARROW_HEADS[idx - 1]);
                                        onDone.run();
                                    });
                        }));
        choices.add(
                new SessionDialogs.Choice(
                        a.getString(R.string.setp_arrows_placement),
                        () -> {
                            String[] labels = new String[ARROW_PLACE_LABELS.length + 1];
                            labels[0] = a.getString(R.string.setp_arrows_inherit);
                            for (int i = 0; i < ARROW_PLACE_LABELS.length; i++)
                                labels[i + 1] = a.getString(ARROW_PLACE_LABELS[i]);
                            int curPlace =
                                    existing != null && existing.has("placement")
                                            ? 1 + Arrays.asList(ARROW_PLACEMENTS).indexOf(existing.optString("placement"))
                                            : 0;
                            ActionSheet.choose(
                                    a,
                                    R.string.setp_arrows_placement,
                                    labels,
                                    curPlace,
                                    idx -> {
                                        updateRelField(
                                                rels,
                                                rel,
                                                "placement",
                                                idx == 0 ? null : ARROW_PLACEMENTS[idx - 1]);
                                        onDone.run();
                                    });
                        }));
        choices.add(
                new SessionDialogs.Choice(
                        a.getString(R.string.setp_arrows_reverse),
                        () -> {
                            String[] labels = {
                                a.getString(R.string.setp_arrows_inherit),
                                a.getString(R.string.setp_arrows_reverse_on),
                                a.getString(R.string.setp_arrows_reverse_off)
                            };
                            int curRev =
                                    existing != null && existing.has("reverse")
                                            ? (existing.optBoolean("reverse") ? 1 : 2)
                                            : 0;
                            ActionSheet.choose(
                                    a,
                                    R.string.setp_arrows_reverse,
                                    labels,
                                    curRev,
                                    idx -> {
                                        updateRelField(
                                                rels,
                                                rel,
                                                "reverse",
                                                idx == 0 ? null : (idx == 1));
                                        onDone.run();
                                    });
                        }));
        if (existing != null && existing.length() > 0) {
            choices.add(
                    new SessionDialogs.Choice(
                            a.getString(R.string.simple_scope_reset),
                            () -> {
                                rels.remove(rel);
                                onDone.run();
                            }));
        }
        a.dialogs.choices(R.string.setp_arrows_relations, choices, false);
    }

    private static void updateRelField(JSONObject rels, String rel, String key, Object val) {
        try {
            JSONObject entry = rels.optJSONObject(rel);
            if (entry == null) entry = new JSONObject();
            if (val == null) entry.remove(key);
            else entry.put(key, val);
            if (entry.length() == 0) rels.remove(rel);
            else rels.put(rel, entry);
        } catch (JSONException ignored) {
        }
    }

    static JSONObject normalizeArrows(JSONObject source) {
        JSONObject out = new JSONObject();
        try {
            JSONObject st = new JSONObject();
            JSONObject srcStyle = source == null ? null : source.optJSONObject("style");
            st.put("head", srcStyle == null ? "triangle" : srcStyle.optString("head", "triangle"));
            st.put(
                    "placement",
                    srcStyle == null ? "target" : srcStyle.optString("placement", "target"));
            st.put("size", srcStyle == null ? 1.0 : clamp(srcStyle.optDouble("size", 1.0), 0.5, 2.5));
            out.put("style", st);
            out.put("mind_tree", source != null && source.optBoolean("mind_tree", false));
            JSONObject rels = new JSONObject();
            JSONObject srcRels = source == null ? null : source.optJSONObject("relations");
            if (srcRels != null) {
                rels = new JSONObject(srcRels.toString());
            } else {
                rels.put("relates_to", new JSONObject().put("placement", "none"));
                rels.put("unset", new JSONObject().put("placement", "none"));
            }
            out.put("relations", rels);
        } catch (JSONException ignored) {
        }
        return out;
    }

    // ------------------------------------------------------------- Graph Display per tab

    private void renderGraphDisplayCard(String subtab, JSONObject appearance, JSONObject projSettings) {
        JSONObject mineAll = appearance == null ? null : appearance.optJSONObject("graph_display");
        JSONObject projAll = projSettings == null ? null : projSettings.optJSONObject("graph_display");
        JSONObject mine = mineAll == null ? null : mineAll.optJSONObject(subtab);
        JSONObject proj = projAll == null ? null : projAll.optJSONObject(subtab);
        boolean hasPersonal = mine != null && mine.length() > 0;
        JSONObject draftTab = new JSONObject();
        if (mine != null) {
            try {
                draftTab = new JSONObject(mine.toString());
            } catch (JSONException ignored) {
            }
        }
        final JSONObject tabValues = draftTab;
        boolean editable = !a.session.isReadOnly();

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_gd_title),
                        null,
                        a.getString(
                                hasPersonal
                                        ? R.string.setp_personal_override
                                        : R.string.setp_project_default),
                        hasPersonal ? Ui.ok(a) : Ui.muted(a),
                        hasPersonal ? Ui.okSoft(a) : Ui.codeBg(a));

        if ("general".equals(subtab)) {
            boolean trans = resolveBool(mine, proj, "transitions", true);
            boolean presence = resolveBool(mine, proj, "agent_presence", true);
            SettingsUi.checkRow(
                    a,
                    card,
                    a.getString(R.string.setp_gd_transitions),
                    null,
                    trans,
                    editable,
                    SettingsUi.putField(tabValues, "transitions"));
            SettingsUi.checkRow(
                    a,
                    card,
                    a.getString(R.string.setp_gd_agent_presence),
                    null,
                    presence,
                    editable,
                    SettingsUi.putField(tabValues, "agent_presence"));
        } else if ("force".equals(subtab)) {
            addNumberSlider(
                    card,
                    R.string.setp_gd_marker_scale,
                    resolveDouble(mine, proj, "marker_scale", 1.35),
                    0.5,
                    2.5,
                    0.05,
                    editable,
                    SettingsUi.putDouble(tabValues, "marker_scale"));
            addNumberSlider(
                    card,
                    R.string.setp_gd_marker_gap,
                    resolveDouble(mine, proj, "marker_gap", 0.55),
                    0.0,
                    2.0,
                    0.05,
                    editable,
                    SettingsUi.putDouble(tabValues, "marker_gap"));
            addNumberSlider(
                    card,
                    R.string.setp_gd_marker_arc,
                    resolveDouble(mine, proj, "marker_arc", 0.4),
                    0.1,
                    1.0,
                    0.01,
                    editable,
                    SettingsUi.putDouble(tabValues, "marker_arc"));
            SettingsGraphNodeSize.render(a, card, mine, proj, tabValues, editable);
        } else if ("mind".equals(subtab)) {
            String align = resolveStr(mine, proj, "align", "left");
            final TextView[] alignValRef = new TextView[1];
            LinearLayout alignRow =
                    SettingsUi.selectRow(
                            a,
                            card,
                            a.getString(R.string.setp_gd_mind_align),
                            a.getString(
                                    "center".equals(align)
                                            ? R.string.setp_gd_align_center
                                            : R.string.setp_gd_align_left),
                            editable,
                            () -> {
                                String[] labels = {
                                    a.getString(R.string.setp_gd_align_left),
                                    a.getString(R.string.setp_gd_align_center)
                                };
                                String curAlign = tabValues.optString("align", align);
                                ActionSheet.choose(
                                        a,
                                        R.string.setp_gd_mind_align,
                                        labels,
                                        "center".equals(curAlign) ? 1 : 0,
                                        i -> {
                                            putSafe(
                                                    tabValues,
                                                    "align",
                                                    i == 1 ? "center" : "left");
                                            if (alignValRef[0] != null)
                                                alignValRef[0].setText(labels[i]);
                                        });
                            });
            if (alignRow.getChildAt(0) instanceof LinearLayout
                    && ((LinearLayout) alignRow.getChildAt(0)).getChildCount() > 1) {
                alignValRef[0] = (TextView) ((LinearLayout) alignRow.getChildAt(0)).getChildAt(1);
            }
            SettingsUi.checkRow(
                    a,
                    card,
                    a.getString(R.string.setp_gd_auto_layout),
                    null,
                    resolveBool(mine, proj, "auto_layout", true),
                    editable,
                    SettingsUi.putField(tabValues, "auto_layout"));
            addNumberSlider(
                    card,
                    R.string.setp_gd_marker_scale,
                    resolveDouble(mine, proj, "marker_scale", 0.7),
                    0.3,
                    2.0,
                    0.05,
                    editable,
                    SettingsUi.putDouble(tabValues, "marker_scale"));
            SettingsUi.checkRow(
                    a,
                    card,
                    a.getString(R.string.setp_gd_show_images),
                    null,
                    resolveBool(mine, proj, "show_images", true),
                    editable,
                    SettingsUi.putField(tabValues, "show_images"));
            int imgSize = resolveInt(mine, proj, "image_size", 260);
            TextView imgLbl =
                    Ui.label(
                            a,
                            a.getString(R.string.setp_gd_image_size, imgSize),
                            14,
                            Ui.text(a),
                            false);
            imgLbl.setPadding(0, Ui.dp(a, 6), 0, 0);
            card.addView(imgLbl);
            SeekBar imgBar = new SeekBar(a);
            imgBar.setMax(54); // 80..620 step 10
            imgBar.setProgress(Math.max(0, Math.min(54, (imgSize - 80) / 10)));
            imgBar.setEnabled(editable);
            imgBar.setOnSeekBarChangeListener(
                    new SeekBar.OnSeekBarChangeListener() {
                        @Override
                        public void onProgressChanged(SeekBar bar, int p, boolean fromUser) {
                            if (!fromUser) return;
                            int v = 80 + p * 10;
                            imgLbl.setText(a.getString(R.string.setp_gd_image_size, v));
                            putSafe(tabValues, "image_size", v);
                        }

                        @Override
                        public void onStartTrackingTouch(SeekBar bar) {}

                        @Override
                        public void onStopTrackingTouch(SeekBar bar) {}
                    });
            card.addView(imgBar);
        } else if ("local".equals(subtab)) {
            int depth = resolveInt(mine, proj, "depth", 2);
            TextView depthLbl =
                    Ui.label(
                            a,
                            a.getString(R.string.setp_gd_local_depth, depth),
                            14,
                            Ui.text(a),
                            false);
            card.addView(depthLbl);
            SeekBar depthBar = new SeekBar(a);
            depthBar.setMax(2); // 1..3
            depthBar.setProgress(Math.max(0, Math.min(2, depth - 1)));
            depthBar.setEnabled(editable);
            depthBar.setOnSeekBarChangeListener(
                    new SeekBar.OnSeekBarChangeListener() {
                        @Override
                        public void onProgressChanged(SeekBar bar, int p, boolean fromUser) {
                            if (!fromUser) return;
                            int v = 1 + p;
                            depthLbl.setText(a.getString(R.string.setp_gd_local_depth, v));
                            putSafe(tabValues, "depth", v);
                        }

                        @Override
                        public void onStartTrackingTouch(SeekBar bar) {}

                        @Override
                        public void onStopTrackingTouch(SeekBar bar) {}
                    });
            card.addView(depthBar);
            SettingsUi.checkRow(
                    a,
                    card,
                    a.getString(R.string.setp_gd_local_rings),
                    null,
                    resolveBool(mine, proj, "rings", true),
                    editable,
                    SettingsUi.putField(tabValues, "rings"));
        }

        if (editable) {
            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 8), 0, 0);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () -> saveGraphDisplayTab(mineAll, subtab, tabValues));
            if (hasPersonal) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.simple_scope_reset),
                        false,
                        true,
                        () -> saveGraphDisplayTab(mineAll, subtab, null));
            }
            card.addView(actions);
        }
    }

    private void addNumberSlider(
            LinearLayout parent,
            int labelRes,
            double initial,
            double min,
            double max,
            double step,
            boolean editable,
            java.util.function.DoubleConsumer onChanged) {
        double clamped = clamp(initial, min, max);
        TextView lbl =
                Ui.label(
                        a,
                        a.getString(labelRes, String.format(Locale.ROOT, "%.2f", clamped)),
                        14,
                        Ui.text(a),
                        false);
        lbl.setPadding(0, Ui.dp(a, 6), 0, 0);
        parent.addView(lbl);
        int steps = (int) Math.round((max - min) / step);
        SeekBar bar = new SeekBar(a);
        bar.setMax(Math.max(1, steps));
        bar.setProgress(Math.max(0, Math.min(steps, (int) Math.round((clamped - min) / step))));
        bar.setEnabled(editable);
        bar.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    @Override
                    public void onProgressChanged(SeekBar seekBar, int p, boolean fromUser) {
                        if (!fromUser) return;
                        double v = Math.round((min + p * step) * 100.0) / 100.0;
                        lbl.setText(a.getString(labelRes, String.format(Locale.ROOT, "%.2f", v)));
                        onChanged.accept(v);
                    }

                    @Override
                    public void onStartTrackingTouch(SeekBar seekBar) {}

                    @Override
                    public void onStopTrackingTouch(SeekBar seekBar) {}
                });
        parent.addView(bar);
    }

    private void saveGraphDisplayTab(JSONObject existingAll, String subtab, JSONObject nextTab) {
        JSONObject merged = new JSONObject();
        if (existingAll != null) {
            try {
                merged = new JSONObject(existingAll.toString());
            } catch (JSONException ignored) {
            }
        }
        try {
            if (nextTab == null || nextTab.length() == 0) merged.remove(subtab);
            else merged.put(subtab, nextTab);
        } catch (JSONException ignored) {
        }
        saveAppearanceGroup("graph_display", merged.length() == 0 ? null : merged);
    }

    private void saveAppearanceGroup(String group, JSONObject valueOrNull) {
        a.call(
                () -> {
                    JSONObject appearance = new JSONObject();
                    appearance.put(group, valueOrNull == null ? JSONObject.NULL : valueOrNull);
                    return a.api.patch(
                            "/api/me",
                            new JSONObject()
                                    .put("prefs", new JSONObject().put("appearance", appearance)));
                },
                ok -> {
                    a.toast(a.getString(R.string.setp_saved));
                    load();
                });
    }

    private String[] labelsFor(int[] res) {
        String[] out = new String[res.length];
        for (int i = 0; i < res.length; i++) out[i] = a.getString(res[i]);
        return out;
    }

    private String labelForChoice(String[] keys, int[] labels, String value) {
        for (int i = 0; i < keys.length; i++) {
            if (keys[i].equals(value)) return a.getString(labels[i]);
        }
        return value;
    }

    private static double clamp(double v, double min, double max) {
        if (Double.isNaN(v)) return min;
        return Math.max(min, Math.min(max, v));
    }

    private static void putSafe(JSONObject obj, String k, Object v) {
        try {
            obj.put(k, v);
        } catch (JSONException ignored) {
        }
    }

    private static boolean resolveBool(JSONObject mine, JSONObject proj, String k, boolean def) {
        if (mine != null && mine.has(k)) return mine.optBoolean(k, def);
        if (proj != null && proj.has(k)) return proj.optBoolean(k, def);
        return def;
    }

    private static double resolveDouble(JSONObject mine, JSONObject proj, String k, double def) {
        if (mine != null && mine.has(k)) return mine.optDouble(k, def);
        if (proj != null && proj.has(k)) return proj.optDouble(k, def);
        return def;
    }

    private static int resolveInt(JSONObject mine, JSONObject proj, String k, int def) {
        if (mine != null && mine.has(k)) return mine.optInt(k, def);
        if (proj != null && proj.has(k)) return proj.optInt(k, def);
        return def;
    }

    private static String resolveStr(JSONObject mine, JSONObject proj, String k, String def) {
        if (mine != null && mine.has(k) && !mine.optString(k).isEmpty()) return mine.optString(k);
        if (proj != null && proj.has(k) && !proj.optString(k).isEmpty()) return proj.optString(k);
        return def;
    }
}
