/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.model.SessionFamilyModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.function.Consumer;

/** The phone session list combines active runs, grouping and saved session contexts. */
final class SessionRail {
    private final SessionDialogs dialogs;
    private final BaseActivity a;
    private final WorkspaceSheet sheet;
    private final LinearLayout live, history, filters, sources;
    private final String parent;
    private final Set<String> collapsed = new HashSet<>();
    private final Set<String> expandedFamilyIds = new HashSet<>();
    private List<JSONObject> runs = Collections.emptyList(), contexts = Collections.emptyList();
    private List<JSONObject> conversations = Collections.emptyList();
    private String query = "", historyQuery = "", historyError = "";
    private int filter, group, source;
    private boolean contextsReady;

    SessionRail(SessionDialogs dialogs, String parent) {
        this.dialogs = dialogs;
        a = dialogs.a;
        this.parent = parent;
        sheet = new WorkspaceSheet(a, R.string.session_switch);
        LinearLayout body = Ui.column(a);
        body.setFocusableInTouchMode(true);
        ScrollView viewport = new ScrollView(a);
        viewport.addView(body);
        viewport.setMinimumHeight(Ui.dp(a, 650));
        sheet.body.addView(viewport, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout tools = Ui.row(a);
        TextView title = Ui.label(a, a.getString(R.string.nav_runs), 15, Ui.text(a), true);
        tools.addView(title, Ui.lp(0, Ui.WRAP, 1));
        if (!a.session.isReadOnly())
            tools.addView(action("+", a.getString(R.string.session_new), new RailOp(RailOp.NEW_SESS, 0, null, null, null)));
        tools.addView(action("↻", a.getString(R.string.refresh), new RailOp(RailOp.REFRESH, 0, null, null, null)));
        body.addView(tools);
        search(body, R.string.rail_search, new RailOp(RailOp.QUERY_RUNS, 0, null, null, null));
        filters = strip(body);
        String[] groups = a.getResources().getStringArray(R.array.rail_groups);
        Button grouping = Ui.button(a, groups[group] + " ▾", false, false);
        grouping.setContentDescription(a.getString(R.string.rail_group));
        grouping.setOnClickListener(new RailOp(RailOp.CHOOSE_GROUP, 0, null, null, grouping));
        body.addView(grouping, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        live = Ui.column(a);
        body.addView(live);
        body.addView(Ui.divider(a));
        body.addView(Ui.heading(a, a.getString(R.string.rail_context)));
        search(body, R.string.session_search, new RailOp(RailOp.QUERY_HIST, 0, null, null, null));
        sources = strip(body);
        history = Ui.column(a);
        body.addView(history);
    }

    void show() {
        sheet.show();
        load();
    }

    private void load() {
        RailOp errToast = new RailOp(RailOp.ERR_TOAST, 0, null, null, null);
        Async.run(a, Async.get(a.api, "/api/agent-sessions"), new RailOp(RailOp.LOAD_RUNS, 0, null, null, null), errToast);
        Async.run(a, Async.get(a.api, "/api/agent-conversations"), new RailOp(RailOp.LOAD_CONVS, 0, null, null, null), errToast);
        Async.run(a, Async.get(a.api, "/api/session-contexts"),
                new RailOp(RailOp.LOAD_CTXS, 0, null, null, null),
                new RailOp(RailOp.ERR_CTXS, 0, null, null, null));
    }

    private TextView action(String label, String description, Runnable run) {
        TextView item = Ui.label(a, label, 14, Ui.text(a), true);
        item.setContentDescription(description);
        item.setGravity(Gravity.CENTER);
        item.setMinimumWidth(Ui.dp(a, 44));
        item.setMinimumHeight(Ui.dp(a, 44));
        item.setPadding(Ui.dp(a, 8), 0, Ui.dp(a, 8), 0);
        Ui.clickable(item, Async.click(run));
        return item;
    }

    private void search(LinearLayout parent, int hint, Consumer<String> change) {
        EditText field = Ui.input(a, a.getString(hint), android.text.InputType.TYPE_CLASS_TEXT);
        field.setSingleLine();
        parent.addView(field);
        field.addTextChangedListener(
                new TextWatcher() {
                    public void beforeTextChanged(
                            CharSequence s, int start, int count, int after) {}

                    public void onTextChanged(CharSequence s, int start, int before, int count) {
                        change.accept(s.toString().trim().toLowerCase(Locale.ROOT));
                    }

                    public void afterTextChanged(Editable s) {}
                });
    }

    private LinearLayout strip(LinearLayout parent) {
        LinearLayout row = Ui.row(a);
        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        scroller.addView(row);
        parent.addView(scroller);
        return row;
    }

    private void chips(LinearLayout row, int labels, int current, int opKind) {
        row.removeAllViews();
        String[] titles = a.getResources().getStringArray(labels);
        for (int i = 0; i < titles.length; i++) {
            TextView chip = action(titles[i], titles[i], new RailOp(opKind, i, null, null, null));
            chip.setSelected(i == current);
            chip.setBackground(
                    Ui.rounded(
                            i == current ? Ui.accentSoft(a) : Ui.cardColor(a), Ui.border(a), a, 8));
            row.addView(chip);
        }
    }

    private void renderRuns() {
        if (live == null) return;
        chips(filters, R.array.rail_filters, filter, RailOp.SET_FILTER);
        live.removeAllViews();
        boolean useFamilyFold = parent == null && filter != 3 && query.isEmpty();
        boolean hasAnyGroup = false;
        if (useFamilyFold) {
            List<JSONObject> visible = new ArrayList<>();
            for (JSONObject run : runs) {
                if (!"archived".equals(run.optString("status"))) visible.add(run);
            }
            SessionFamilyModel.FoldResult folded = SessionFamilyModel.fold(visible);
            Map<String, List<SessionFamilyModel.Family>> familyGroups =
                    group == 0 ? new LinkedHashMap<>() : new TreeMap<>(String.CASE_INSENSITIVE_ORDER);
            for (SessionFamilyModel.Family fam : folded.families) {
                boolean famActive = fam.totalRunningCount > 0;
                if (filter == 1 && !famActive || filter == 2 && famActive) continue;
                String gk = familyGroupKey(fam);
                List<SessionFamilyModel.Family> bucket = familyGroups.get(gk);
                if (bucket == null) {
                    bucket = new ArrayList<>();
                    familyGroups.put(gk, bucket);
                }
                bucket.add(fam);
            }
            hasAnyGroup = !familyGroups.isEmpty();
            for (Map.Entry<String, List<SessionFamilyModel.Family>> entry : familyGroups.entrySet()) {
                if (addGroupHeading(entry.getKey(), entry.getValue().size())) continue;
                for (SessionFamilyModel.Family fam : entry.getValue()) {
                    View parentRow = buildRunItem(
                            fam.root, fam.isOrphanChildRoot ? fam.rootRelation : SessionFamilyModel.REL_NONE, false);
                    live.addView(fam.hasChildren()
                            ? SessionFamilyUi.buildFamilyBlock(
                                    a, fam, parentRow, expandedFamilyIds, null, false,
                                    child -> buildRunItem(child, SessionFamilyModel.childRelation(child), true))
                            : parentRow);
                }
            }
        } else {
            Map<String, List<JSONObject>> groups =
                    group == 0 ? new LinkedHashMap<>() : new TreeMap<>(String.CASE_INSENSITIVE_ORDER);
            for (JSONObject run : runs) {
                if ("archived".equals(run.optString("status"))) continue;
                if (parent != null && !parent.equals(SessionFamilyModel.parentKey(run))) continue;
                boolean active = Transcript.isActive(run);
                if (filter == 1 && !active
                        || filter == 2 && active
                        || filter == 3 && SessionFamilyModel.relationOf(run) == SessionFamilyModel.REL_NONE) continue;
                String title = SessionDialogs.title(run);
                String shown = Transcript.shownStatus(run);
                String status = RunActivity.statusLabel(a, shown);
                String worktree = fields(run.optJSONObject("worktree"), "branch", "path");
                String searchable =
                        (title
                                        + " "
                                        + status
                                        + " "
                                        + worktree
                                        + " "
                                        + fields(
                                                run,
                                                "id",
                                                "task_ref",
                                                "agent",
                                                "model",
                                                "platform_label",
                                                "platform",
                                                "parent_id",
                                                "side_chat_of",
                                                "forked_from",
                                                "error"))
                                .toLowerCase(Locale.ROOT);
                if (!searchable.contains(query)) continue;
                String gk = runGroupKey(run, active, shown);
                List<JSONObject> bucket = groups.get(gk);
                if (bucket == null) {
                    bucket = new ArrayList<>();
                    groups.put(gk, bucket);
                }
                bucket.add(run);
            }
            hasAnyGroup = !groups.isEmpty();
            for (Map.Entry<String, List<JSONObject>> entry : groups.entrySet()) {
                if (addGroupHeading(entry.getKey(), entry.getValue().size())) continue;
                for (JSONObject run : entry.getValue()) {
                    live.addView(buildRunItem(run, SessionFamilyModel.relationOf(run), false));
                }
            }
        }
        boolean external = false;
        for (JSONObject conversation : conversations) {
            if (!AgentConversationActivity.matches(conversation, AgentConversationActivity.label(a,conversation), query, filter)) continue;
            if (!external) live.addView(Ui.heading(a,a.getString(R.string.ext_agents)));
            external = true;
            View row = AgentConversationActivity.addRow(a,live,conversation);
            row.setOnClickListener(new RailOp(RailOp.OPEN_CONV, 0, null, conversation, null));
        }
        if (!hasAnyGroup && !external) live.addView(Ui.small(a, a.getString(R.string.session_empty)));
    }

    private boolean addGroupHeading(String groupTitle, int count) {
        String key = group + "/" + groupTitle;
        boolean isFolded = collapsed.contains(key);
        String label = groupTitle + " (" + count + ")";
        TextView heading = action((isFolded ? "▸  " : "▾  ") + label, label,
                new RailOp(RailOp.TOGGLE_GROUP, 0, key, null, null));
        heading.setGravity(Gravity.CENTER_VERTICAL);
        live.addView(heading);
        return isFolded;
    }

    private String runDetail(JSONObject run) {
        String meta = fields(run, "platform_label", "task_ref");
        String status = RunActivity.statusLabel(a, Transcript.shownStatus(run));
        return meta.isEmpty() ? status : (status + " · " + meta);
    }

    private String familyGroupKey(SessionFamilyModel.Family fam) {
        if (group == 0) {
            if (fam.totalRunningCount > 0) return a.getString(R.string.status_active);
            String rootShown = Transcript.shownStatus(fam.root);
            if ("errored".equals(rootShown) || "failed".equals(rootShown) || fam.hasErroredChild) {
                return a.getString(R.string.run_errored);
            }
            return a.getString(R.string.label_completed);
        }
        return runGroupKey(fam.root, fam.totalRunningCount > 0, Transcript.shownStatus(fam.root));
    }

    private String runGroupKey(JSONObject run, boolean active, String shown) {
        switch (group) {
            case 1:
                return first(run.optJSONObject("worktree"), R.string.rail_no_worktree, "branch", "path");
            case 2:
                return first(run, R.string.rail_unassigned, "agent", "platform_label");
            case 3:
                return first(run, R.string.rail_no_task, "task_ref");
            default:
                return a.getString(
                        active
                                ? R.string.status_active
                                : "errored".equals(shown)
                                        ? R.string.run_errored
                                        : R.string.label_completed);
        }
    }

    private void renderHistory() {
        if (history == null) return;
        chips(sources, R.array.rail_sources, source, RailOp.SET_SOURCE);
        history.removeAllViews();
        if (!historyError.isEmpty()) {
            history.addView(Ui.small(a, historyError));
            return;
        }
        for (JSONObject record : contexts) {
            String src = value(record, "source");
            if (source == 1 && !"internal".equals(src) || source == 2 && !"external".equals(src))
                continue;
            if (!(SessionDialogs.title(record)
                            + " "
                            + fields(record, "id", "agent", "source", "task_ref"))
                    .toLowerCase(Locale.ROOT)
                    .contains(historyQuery)) continue;
            history.addView(buildItemView(
                    history, record, fields(record, "agent", "task_ref"),
                    SessionFamilyModel.REL_NONE, false));
        }
        if (history.getChildCount() == 0)
            history.addView(
                    Ui.small(
                            a,
                            a.getString(
                                    contextsReady ? R.string.session_empty : R.string.loading)));
    }

    private View buildRunItem(JSONObject run, int relationTag, boolean compactChild) {
        return buildItemView(live, run, runDetail(run), relationTag, compactChild);
    }

    private View buildItemView(
            LinearLayout list,
            JSONObject record,
            String detail,
            int relationTag,
            boolean compactChild) {
        LinearLayout row = Ui.card(a);
        row.setMinimumHeight(Ui.dp(a, compactChild ? 40 : 44));
        LinearLayout titleLine = Ui.row(a);
        if (list == live) {
            String unseenOutcome = BadgeStore.get().sessionUnseen(record.optString("id"));
            if (!unseenOutcome.isEmpty()) {
                boolean waitRing = "waiting".equals(unseenOutcome);
                titleLine.addView(Ui.unreadDot(a, Ui.unreadBadge(a), waitRing));
            }
        }
        titleLine.addView(Ui.oneLine(Ui.label(a, SessionDialogs.title(record), compactChild ? 13 : 14, Ui.text(a), true)),
                Ui.lp(0, Ui.WRAP, 1));
        row.addView(titleLine);
        TextView roleBadge = SessionFamilyUi.relationBadgeView(a, relationTag);
        if (roleBadge != null) {
            LinearLayout metaRow = Ui.row(a);
            metaRow.setPadding(0, Ui.dp(a, 2), 0, 0);
            metaRow.addView(roleBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            if (!detail.isEmpty()) {
                metaRow.addView(Ui.oneLine(Ui.small(a, detail)), Ui.lp(0, Ui.WRAP, 1));
            }
            row.addView(metaRow);
        } else if (!detail.isEmpty()) {
            row.addView(Ui.small(a, detail));
        }
        int isLive = list == live ? 1 : 0;
        RailOp openAction = new RailOp(RailOp.OPEN_ITEM, isLive, null, record, null);
        Ui.clickable(row, openAction);
        ActionSheet.bindLongPress(row, new RailOp(RailOp.LONG_ITEM, isLive, null, record, null));
        return row;
    }

    private final class RailOp
            implements Runnable, View.OnClickListener, Consumer<String>, Async.Done<JSONObject>, Async.Failed {
        static final int NEW_SESS = 1, REFRESH = 2, QUERY_RUNS = 3, QUERY_HIST = 4, CHOOSE_GROUP = 5,
                LOAD_RUNS = 6, LOAD_CONVS = 7, LOAD_CTXS = 8, ERR_TOAST = 9, ERR_CTXS = 10,
                SET_FILTER = 11, SET_SOURCE = 12, OPEN_CONV = 13, TOGGLE_GROUP = 14,
                OPEN_ITEM = 15, LONG_ITEM = 16;
        final int kind, idx;
        final String key;
        final JSONObject obj;
        final Button btn;

        RailOp(int kind, int idx, String key, JSONObject obj, Button btn) {
            this.kind = kind;
            this.idx = idx;
            this.key = key;
            this.obj = obj;
            this.btn = btn;
        }

        @Override public void onClick(View v) { run(); }

        @Override public void run() {
            switch (kind) {
                case NEW_SESS:
                    sheet.dismiss();
                    dialogs.launch();
                    break;
                case REFRESH:
                    load();
                    break;
                case CHOOSE_GROUP: {
                    String[] groups = a.getResources().getStringArray(R.array.rail_groups);
                    ActionSheet.choose(a, R.string.rail_group, groups, group, pos -> {
                        group = pos;
                        btn.setText(groups[pos] + " ▾");
                        renderRuns();
                    });
                    break;
                }
                case SET_FILTER:
                    filter = idx;
                    renderRuns();
                    break;
                case SET_SOURCE:
                    source = idx;
                    renderHistory();
                    break;
                case OPEN_CONV:
                    sheet.dismiss();
                    AgentConversationActivity.open(a, obj);
                    break;
                case TOGGLE_GROUP:
                    if (!collapsed.add(key)) collapsed.remove(key);
                    renderRuns();
                    break;
                case OPEN_ITEM:
                    sheet.dismiss();
                    if (idx == 1) dialogs.open(obj);
                    else dialogs.historyActions(obj);
                    break;
                case LONG_ITEM: {
                    Runnable openAct = new RailOp(OPEN_ITEM, idx, null, obj, null);
                    Runnable reloadAct = new RailOp(REFRESH, 0, null, null, null);
                    if (idx == 1) {
                        JSONObject saved = null;
                        for (JSONObject c : contexts) {
                            if (obj.optString("id").equals(c.optString("id"))) { saved = c; break; }
                        }
                        SessionMenu.show(a, obj, saved, true, openAct, reloadAct, reloadAct);
                    } else {
                        SessionMenu.showForHistory(a, obj, openAct, reloadAct);
                    }
                    break;
                }
                default:
                    break;
            }
        }

        @Override public void accept(String s) {
            if (kind == QUERY_RUNS) { query = s; renderRuns(); }
            else if (kind == QUERY_HIST) { historyQuery = s; renderHistory(); }
        }

        @Override public void ok(JSONObject result) {
            if (kind == LOAD_RUNS) {
                if (!sheet.isShowing()) return;
                runs = Transcript.sortSessions(result.optJSONArray("sessions"));
                renderRuns();
            } else if (kind == LOAD_CONVS) {
                if (!sheet.isShowing()) return;
                conversations = SessionThread.objects(result.optJSONArray("conversations"));
                renderRuns();
            } else if (kind == LOAD_CTXS) {
                contexts = SessionThread.objects(result.optJSONArray("sessions"));
                contextsReady = true;
                historyError = "";
                renderHistory();
            }
        }

        @Override public void error(ApiException err) {
            if (!sheet.isShowing()) return;
            if (kind == ERR_TOAST) a.toastError(err);
            else if (kind == ERR_CTXS) { historyError = err.getMessage(); renderHistory(); }
        }
    }

    private static String value(JSONObject record, String key) {
        return record == null || record.isNull(key) ? "" : record.optString(key).trim();
    }

    private static String fields(JSONObject record, String... keys) {
        List<String> parts = new ArrayList<>();
        for (String key : keys) {
            String item = value(record, key);
            if (!item.isEmpty()) parts.add(item);
        }
        return android.text.TextUtils.join(" ", parts);
    }

    private String first(JSONObject record, int fallback, String... keys) {
        for (String key : keys) {
            String name = value(record, key);
            if (!name.isEmpty()) return name;
        }
        return a.getString(fallback);
    }
}
