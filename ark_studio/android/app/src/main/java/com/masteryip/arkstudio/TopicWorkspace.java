/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.content.Context;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.*;

import com.masteryip.arkstudio.model.MapScopeFoldState;
import com.masteryip.arkstudio.model.ResearchTreeLayout;
import com.masteryip.arkstudio.ui.*;

import org.json.JSONObject;

import java.util.*;
import java.util.function.Consumer;

final class TopicWorkspace {
    private TopicWorkspace() {}

    static Button control(Context c, CharSequence label, boolean selected, Runnable click) {
        Button button = Ui.button(c, label, false, false);
        button.setSelected(selected);
        button.setTextSize(12);
        button.setMinWidth(0);
        button.setMinimumWidth(0);
        button.setMinHeight(Ui.dp(c, 36));
        button.setMinimumHeight(Ui.dp(c, 36));
        button.setPadding(Ui.dp(c, 8), 0, Ui.dp(c, 8), 0);
        button.setBackground(
                Ui.rounded(selected ? Ui.accentSoft(c) : Ui.cardColor(c), Ui.border(c), c, 6));
        button.setTextColor(selected ? Ui.color(c, R.color.ark_link) : Ui.text(c));
        button.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(click));
        return button;
    }

    static void watch(EditText field, Consumer<String> update) {
        field.addTextChangedListener(
                new TextWatcher() {
                    public void afterTextChanged(Editable value) {
                        update.accept(value.toString());
                    }

                    public void beforeTextChanged(CharSequence s, int st, int n, int a) {}

                    public void onTextChanged(CharSequence s, int st, int before, int count) {}
                });
    }

    static void search(ResearchActivity a) {
        if (a.topicSearchRow != null && a.topicSearchRow.getParent() == a.content) return;
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        a.topicSearchRow = row;
        EditText keyword = Ui.input(a, a.getString(R.string.tp_keyword), InputType.TYPE_CLASS_TEXT);
        keyword.setTextSize(13);
        keyword.setSingleLine();
        keyword.setText(a.query);
        row.addView(keyword, Ui.lp(0, Ui.WRAP, 1));
        watch(
                keyword,
                raw -> {
                    a.query = raw.trim();
                    a.keywordHandler.removeCallbacks(a.updateKeyword);
                    a.keywordHandler.postDelayed(a.updateKeyword, 180);
                });
        if (!a.session.isReadOnly())
            row.addView(
                    control(a, a.getString(R.string.rs_new_topic), true, () -> a.create("topic")));
        Button explore = control(a, "☰", false, () -> explorer(a));
        explore.setContentDescription(a.getString(R.string.tp_explore));
        row.addView(explore, Ui.lp(Ui.dp(a, 44), Ui.WRAP));
        a.content.addView(row, 0);
    }

    static void lines(ResearchActivity a) {
        a.content.addView(Ui.heading(a, a.getString(R.string.rs_lines)));
        EditText search = Ui.input(a, a.getString(R.string.tp_filter), InputType.TYPE_CLASS_TEXT);
        search.setSingleLine();
        search.setText(a.query);
        a.content.addView(search);
        LinearLayout list = Ui.column(a);
        a.content.addView(list);
        Runnable refresh =
                new Runnable() {
                    public void run() {
                        list.removeAllViews();
                        lineRows(
                                a,
                                list,
                                a.query.toLowerCase(Locale.ROOT),
                                a.picked,
                                a.folded,
                                this,
                                a::openRef);
                    }
                };
        watch(
                search,
                q -> {
                    a.query = q.trim();
                    refresh.run();
                });
        refresh.run();
    }

    private static void lineRows(
            ResearchActivity a,
            LinearLayout host,
            String query,
            Set<String> picked,
            Set<String> folded,
            Runnable refresh,
            Consumer<String> open) {
        final String selectMode = "line-picker";
        boolean selecting = folded.contains(selectMode) || !picked.isEmpty();
        LinearLayout actions = Ui.row(a);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        if (selecting) {
            actions.addView(
                    Ui.small(a, a.getString(R.string.tp_picked_n, picked.size())),
                    Ui.lp(0, Ui.WRAP, 1));
            actions.addView(
                    control(
                            a,
                            a.getString(R.string.tp_clear_lines),
                            false,
                            () -> {
                                picked.clear();
                                folded.remove(selectMode);
                                refresh.run();
                            }));
            if (!picked.isEmpty())
                actions.addView(
                        control(
                                a,
                                a.getString(R.string.rs_combine, picked.size()),
                                true,
                                () -> open.accept(android.text.TextUtils.join(" ", picked))));
        } else {
            actions.addView(new View(a), Ui.lp(0, 1, 1));
            actions.addView(
                    control(
                            a,
                            a.getString(R.string.tp_pick_lines),
                            false,
                            () -> {
                                folded.add(selectMode);
                                refresh.run();
                            }));
        }
        host.addView(actions);
        List<Row> allRows = compactLineTree(a.branches, !query.isEmpty());
        int[] allDepths = new int[allRows.size()];
        for (int i = 0; i < allRows.size(); i++) allDepths[i] = allRows.get(i).depth;
        int[] descCounts = ResearchTreeLayout.computeDescendantCounts(allDepths);
        int[] directCounts = ResearchTreeLayout.computeDirectChildCounts(allDepths);
        boolean searching = !query.isEmpty();
        List<Row> visRows = new ArrayList<>();
        List<ResearchTreeLayout.VisibleInput> visInputs = new ArrayList<>();
        int hidden = Integer.MAX_VALUE;
        for (int i = 0; i < allRows.size(); i++) {
            Row row = allRows.get(i);
            if (row.depth <= hidden) hidden = Integer.MAX_VALUE;
            if (searching
                    && !(row.key + " " + row.label).toLowerCase(Locale.ROOT).contains(query))
                continue;
            if (!searching && row.depth > hidden) continue;
            boolean isFolded = row.children && folded.contains(row.key);
            if (isFolded) hidden = row.depth;
            visRows.add(row);
            visInputs.add(new ResearchTreeLayout.VisibleInput(i, row.depth, row.children, isFolded));
        }
        List<ResearchTreeLayout.RowSpec> specs =
                ResearchTreeLayout.buildVisibleSpecs(visInputs, descCounts, directCounts, searching);
        int shown = visRows.size();
        for (int i = 0; i < visRows.size(); i++) {
            Row row = visRows.get(i);
            ResearchTreeLayout.RowSpec spec = specs.get(i);
            if (spec.isGroupStart) {
                host.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.dp(a, 1), 0, 2, 0, 2));
            }
            boolean active = picked.contains(row.key) || row.key.equals(a.ref);
            LinearLayout entry = Ui.row(a);
            entry.setGravity(Gravity.CENTER_VERTICAL);
            entry.setMinimumHeight(Ui.dp(a, ResearchTreeLayout.minRowHeightDp(spec.visualDepth)));
            entry.setPadding(0, 0, Ui.dp(a, 4), 0);
            Runnable onFold =
                    spec.hasChildren
                            ? () -> {
                                if (!folded.remove(row.key)) folded.add(row.key);
                                refresh.run();
                            }
                            : null;
            ResearchTreeGuideView guide =
                    new ResearchTreeGuideView(
                            a, spec, active, onFold, a.getString(R.string.rs_toggle, row.label));
            entry.addView(guide, Ui.lp(guide.railWidthPx(), Ui.MATCH));
            Runnable toggle =
                    () -> {
                        if (!picked.remove(row.key)) picked.add(row.key);
                        folded.add(selectMode);
                        refresh.run();
                    };
            LinearLayout labels = Ui.column(a);
            labels.setGravity(Gravity.CENTER_VERTICAL);
            int vPad = Ui.dp(a, ResearchTreeLayout.verticalPaddingDp(spec.visualDepth));
            labels.setPadding(Ui.dp(a, 4), vPad, Ui.dp(a, 4), vPad);
            LinearLayout titleRow = Ui.row(a);
            titleRow.setGravity(Gravity.CENTER_VERTICAL);
            String displayLabel = searching ? row.key.replaceFirst("^[^:]+:", "") : row.label;
            int titleColor = ResearchTreeGuideView.titleColor(a, spec.visualDepth, active);
            TextView lineLabel =
                    Ui.oneLine(
                            Ui.label(
                                    a,
                                    displayLabel,
                                    ResearchTreeLayout.titleSizeSp(spec.visualDepth),
                                    titleColor,
                                    active));
            if (!active && ResearchTreeLayout.isTitleMediumWeight(spec.visualDepth)) {
                lineLabel.setTypeface(Ui.medium(a));
            }
            lineLabel.setEllipsize(android.text.TextUtils.TruncateAt.END);
            titleRow.addView(lineLabel, Ui.lp(Ui.WRAP, Ui.WRAP));
            String state = lineStatus(row, a.branches);
            TextView badge = statusBadge(a, state);
            if (badge != null) {
                titleRow.addView(badge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
            }
            labels.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));
            StringBuilder subBuf = new StringBuilder();
            if (spec.descendantCount > 0) {
                subBuf.append(a.getString(R.string.rs_sublines_n, spec.descendantCount)).append(" · ");
            }
            subBuf.append(a.getString(R.string.rs_members_n, lineMemberCount(row, a.branches)));
            String lineAgo = com.masteryip.arkstudio.ui.Fmt.ago(a, lineLastActivity(row, a.branches));
            if (!lineAgo.isEmpty()) subBuf.append(" · ").append(lineAgo);
            labels.addView(Ui.oneLine(Ui.small(a, subBuf.toString())));
            Ui.clickable(
                    labels,
                    v -> {
                        if (selecting) toggle.run();
                        else open.accept(row.key);
                    });
            boolean isPicked = picked.contains(row.key);
            String lineName = row.data != null && !text(row.data, "name").isEmpty()
                    ? text(row.data, "name") : row.key;
            List<ActionSheet.Item> lineExtra = Collections.singletonList(ActionSheet.Item.of(
                    "select_line",
                    a.getString(isPicked ? R.string.cm_unselect_line : R.string.cm_select_line),
                    R.drawable.ic_pulse_check, 0, toggle));
            LineMenu.attach(
                    a, labels, lineName, row.key, true, a.session.isReadOnly(),
                    () -> open.accept(row.key), null, lineExtra);
            entry.addView(labels, Ui.lp(0, Ui.WRAP, 1));
            JSONObject linked = row.data == null ? null : row.data.optJSONObject("topic");
            if (linked != null && !selecting) {
                TextView chip =
                        Ui.chip(
                                a,
                                a.getString(R.string.shell_topics),
                                Ui.accent(a),
                                Ui.accentSoft(a));
                chip.setContentDescription(linked.optString("title", linked.optString("uid")));
                Ui.clickable(chip, v -> open.accept(text(linked, "uid")));
                entry.addView(chip);
            }
            if (selecting) {
                CheckBox mark = new CheckBox(a);
                mark.setContentDescription(a.getString(R.string.rs_select_line, row.key));
                mark.setChecked(picked.contains(row.key));
                mark.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(toggle));
                entry.addView(mark);
            }
            host.addView(entry);
        }
        if (shown == 0) host.addView(Ui.small(a, a.getString(R.string.tp_no_lines)));
    }

    static void explorer(ResearchActivity a) {
        WorkspaceSheet sheet = new WorkspaceSheet(a, R.string.tp_explore);
        EditText keyword = Ui.input(a, a.getString(R.string.tp_filter), InputType.TYPE_CLASS_TEXT);
        keyword.setSingleLine();
        sheet.body.addView(keyword);
        ScrollView scroll = new ScrollView(a);
        LinearLayout list = Ui.column(a);
        scroll.addView(list);
        sheet.body.addView(
                scroll,
                Ui.lp(
                        Ui.MATCH,
                        Ui.dp(
                                a,
                                Math.min(
                                        410,
                                        a.getResources().getConfiguration().screenHeightDp / 2))));
        LinkedHashSet<String> picked = new LinkedHashSet<>();
        String foldProjId = a.session == null ? "" : (a.session.projectId == null ? "" : a.session.projectId);
        Set<String> closed = UiModeStore.loadMapScopeClosed(
                a, a.session, foldProjId, "full_explorer", MapScopeFoldState.FULL_EXPLORER_DEFAULTS);
        Runnable persistClosed = () -> UiModeStore.saveMapScopeClosed(
                a, a.session, foldProjId, "full_explorer", closed);
        String[] sectionKeys = {
                MapScopeFoldState.SEC_TOPICS,
                MapScopeFoldState.SEC_LINES,
                MapScopeFoldState.SEC_OUTLINE
        };
        Runnable render =
                new Runnable() {
                    public void run() {
                        list.removeAllViews();
                        String q = keyword.getText().toString().trim().toLowerCase(Locale.ROOT);
                        boolean searching = !q.isEmpty();
                        for (int group = 0; group < 3; group++) {
                            int heading =
                                    group == 0
                                            ? R.string.shell_topics
                                            : group == 1 ? R.string.rs_lines : R.string.tp_outline;
                            String section = sectionKeys[group];
                            boolean secFolded = MapScopeFoldState.isFolded(closed, section, searching);
                            TextView head =
                                    Ui.heading(
                                            a,
                                            (secFolded ? "▸  " : "▾  ")
                                                    + a.getString(heading));
                            Ui.clickable(
                                    head,
                                    v -> {
                                        MapScopeFoldState.toggle(closed, section);
                                        persistClosed.run();
                                        run();
                                    });
                            list.addView(head);
                            if (secFolded) continue;
                            List<Row> entries;
                            if (group == 0) entries = topicTree(a.topics);
                            else if (group == 1) {
                                lineRows(
                                        a,
                                        list,
                                        q,
                                        picked,
                                        closed,
                                        () -> {
                                            persistClosed.run();
                                            run();
                                        },
                                        ref -> {
                                            sheet.dismiss();
                                            a.openRef(ref);
                                        });
                                continue;
                            } else {
                                entries = new ArrayList<>();
                                for (JSONObject unit : rows(a.detail.optJSONArray("members"))) {
                                    JSONObject m = unit.optJSONObject("member");
                                    entries.add(
                                            new Row(
                                                    text(unit, "uid"),
                                                    text(unit, "title"),
                                                    unit,
                                                    m == null ? 0 : m.optInt("depth")));
                                }
                            }
                            int[] entryDepths = new int[entries.size()];
                            for (int i = 0; i < entries.size(); i++) entryDepths[i] = entries.get(i).depth;
                            int[] entryDesc = ResearchTreeLayout.computeDescendantCounts(entryDepths);
                            int[] entryDirect = ResearchTreeLayout.computeDirectChildCounts(entryDepths);
                            List<Row> visEntries = new ArrayList<>();
                            List<ResearchTreeLayout.VisibleInput> visInputs = new ArrayList<>();
                            int hidden = Integer.MAX_VALUE;
                            final int scope = group;
                            for (int i = 0; i < entries.size(); i++) {
                                Row entry = entries.get(i);
                                if (entry.depth <= hidden) hidden = Integer.MAX_VALUE;
                                if (!q.isEmpty()
                                        && !(entry.key + " " + entry.label)
                                                .toLowerCase(Locale.ROOT)
                                                .contains(q)) continue;
                                if (q.isEmpty() && entry.depth > hidden) continue;
                                boolean isFolded =
                                        entry.children && MapScopeFoldState.isFolded(closed, entry.key, searching);
                                if (isFolded) hidden = entry.depth;
                                visEntries.add(entry);
                                visInputs.add(new ResearchTreeLayout.VisibleInput(i, entry.depth, entry.children, isFolded));
                            }
                            List<ResearchTreeLayout.RowSpec> specs =
                                    ResearchTreeLayout.buildVisibleSpecs(visInputs, entryDesc, entryDirect, searching);
                            for (int i = 0; i < visEntries.size(); i++) {
                                Row entry = visEntries.get(i);
                                ResearchTreeLayout.RowSpec spec = specs.get(i);
                                if (spec.isGroupStart) {
                                    list.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.dp(a, 1), 0, 2, 0, 2));
                                }
                                boolean active = entry.key.equals(a.ref);
                                LinearLayout row = Ui.row(a);
                                row.setGravity(Gravity.CENTER_VERTICAL);
                                row.setMinimumHeight(Ui.dp(a, ResearchTreeLayout.minRowHeightDp(spec.visualDepth)));
                                Runnable onFold =
                                        spec.hasChildren
                                                ? () -> {
                                                    MapScopeFoldState.toggle(closed, entry.key);
                                                    persistClosed.run();
                                                    run();
                                                }
                                                : null;
                                ResearchTreeGuideView guide =
                                        new ResearchTreeGuideView(
                                                a, spec, active, onFold, a.getString(R.string.rs_toggle, entry.label));
                                row.addView(guide, Ui.lp(guide.railWidthPx(), Ui.MATCH));
                                LinearLayout labelCol = Ui.column(a);
                                labelCol.setGravity(Gravity.CENTER_VERTICAL);
                                int vPad = Ui.dp(a, ResearchTreeLayout.verticalPaddingDp(spec.visualDepth));
                                labelCol.setPadding(Ui.dp(a, 4), vPad, Ui.dp(a, 4), vPad);
                                LinearLayout titleRow = Ui.row(a);
                                titleRow.setGravity(Gravity.CENTER_VERTICAL);
                                int titleColor = ResearchTreeGuideView.titleColor(a, spec.visualDepth, active);
                                TextView label = Ui.oneLine(Ui.label(
                                        a,
                                        entry.label,
                                        ResearchTreeLayout.titleSizeSp(spec.visualDepth),
                                        titleColor,
                                        active));
                                if (!active && ResearchTreeLayout.isTitleMediumWeight(spec.visualDepth)) {
                                    label.setTypeface(Ui.medium(a));
                                }
                                label.setEllipsize(android.text.TextUtils.TruncateAt.END);
                                titleRow.addView(label, Ui.lp(Ui.WRAP, Ui.WRAP));
                                if (scope == 0 && entry.data != null) {
                                    TextView stBadge = statusBadge(a, text(entry.data, "status").toLowerCase(Locale.ROOT));
                                    if (stBadge != null) {
                                        titleRow.addView(stBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
                                    }
                                }
                                labelCol.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));
                                if (scope == 0 && entry.data != null) {
                                    int mc = entry.data.optInt("member_count", -1);
                                    String ago = com.masteryip.arkstudio.ui.Fmt.ago(a, firstTimestamp(entry.data));
                                    StringBuilder sb = new StringBuilder();
                                    if (mc >= 0) sb.append(a.getString(R.string.rs_members_n, mc));
                                    if (!ago.isEmpty()) {
                                        if (sb.length() > 0) sb.append(" · ");
                                        sb.append(ago);
                                    }
                                    if (sb.length() > 0) {
                                        labelCol.addView(Ui.oneLine(Ui.small(a, sb.toString())));
                                    }
                                }
                                row.addView(labelCol, Ui.lp(0, Ui.WRAP, 1));
                                Ui.clickable(
                                        labelCol,
                                        v -> {
                                            sheet.dismiss();
                                            if (scope == 2) a.unit(entry.data);
                                            else a.openRef(entry.key);
                                        });
                                if (entry.data != null) {
                                    NodeMenu.attach(a, labelCol, entry.data);
                                }
                                list.addView(row);
                            }
                        }
                    }
                };
        watch(keyword, q -> render.run());
        render.run();
        sheet.show();
    }

    private static TextView statusBadge(ResearchActivity a, String status) {
        if (status == null || status.isEmpty() || "active".equals(status) || "open".equals(status)) {
            return null;
        }
        int fg;
        int bg;
        switch (status) {
            case "stalled":
                fg = Ui.warn(a);
                bg = Ui.warnSoft(a);
                break;
            case "done":
                fg = Ui.ok(a);
                bg = Ui.okSoft(a);
                break;
            case "blocked":
                fg = Ui.danger(a);
                bg = Ui.dangerSoft(a);
                break;
            default:
                fg = Ui.muted(a);
                bg = Ui.codeBg(a);
                break;
        }
        TextView pill = Ui.oneLine(Ui.mediumLabel(a, Labels.of(a, status), 10.5f, fg));
        pill.setBackground(Ui.rounded(bg, 0, a, 999));
        pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 1.5f), Ui.dp(a, 6.5f), Ui.dp(a, 1.5f));
        return pill;
    }
}
