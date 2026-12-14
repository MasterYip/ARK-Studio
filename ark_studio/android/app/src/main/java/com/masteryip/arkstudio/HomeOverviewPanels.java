/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.drawable.Drawable;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.style.ForegroundColorSpan;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;

/** Project overview sections below the Home message center, using the same read models as Web. */
final class HomeOverviewPanels {
    private final ShellActivity a;
    private final LinearLayout parent;
    private final java.util.Map<String,JSONObject> people = new java.util.HashMap<>();
    private static final String OPEN = "inbox,open,active,blocked,review";

    static void append(
            ShellActivity a, LinearLayout parent, JSONObject overview, JSONObject support, JSONArray directory) {
        append(a, parent, overview, support, directory, false);
    }

    static void append(
            ShellActivity a, LinearLayout parent, JSONObject overview, JSONObject support,
            JSONArray directory, boolean skipDevices) {
        HomeOverviewPanels cards = new HomeOverviewPanels(a, parent);
        for (JSONObject person : SessionThread.objects(directory))
            cards.people.put(person.optString("username"), person);
        if (overview != null) cards.due(overview, support);
        if (!skipDevices) cards.devices(support);
        if (overview != null) {
            cards.pipeline(overview.optJSONArray("stages"));
            cards.team(overview);
            cards.research(overview.optJSONObject("research"));
        }
    }

    private HomeOverviewPanels(ShellActivity a, LinearLayout parent) {
        this.a = a;
        this.parent = parent;
    }

    private LinearLayout section(int title, int link, Runnable action) {
        LinearLayout box = Ui.card(a);
        parent.addView(box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 6));
        int pad = Ui.dp(a, 12);
        box.setPadding(pad, pad, pad, pad);
        LinearLayout head = Ui.row(a);
        head.setGravity(Gravity.CENTER_VERTICAL);
        TextView heading = Ui.label(a, a.getString(title), 12, Ui.muted(a), true);
        heading.setAllCaps(true);
        heading.setLetterSpacing(.09f);
        head.addView(heading, Ui.lp(0, Ui.WRAP, 1));
        if (action != null) {
            TextView go = Ui.label(a, a.getString(link), 12, Ui.accent(a), true);
            go.setGravity(Gravity.CENTER);
            go.setMinHeight(Ui.dp(a, 44));
            Ui.clickable(go, com.masteryip.arkstudio.ui.Async.click(action));
            head.addView(go);
        }
        box.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        return box;
    }

    private LinearLayout row(LinearLayout box, String label, String value, Runnable action) {
        LinearLayout line = Ui.row(a);
        line.setGravity(Gravity.CENTER_VERTICAL);
        line.setMinimumHeight(Ui.dp(a, 44));
        TextView text = Ui.label(a, label, 14, Ui.text(a), false);
        text.setMaxLines(2);
        text.setEllipsize(TextUtils.TruncateAt.END);
        line.addView(text, Ui.lp(0, Ui.WRAP, 1));
        if (!value.isEmpty()) {
            TextView number = Ui.label(a, value, 11, Ui.muted(a), false);
            number.setMaxLines(2);
            number.setMaxWidth(Ui.dp(a, 136));
            line.addView(number);
        }
        if (action != null) Ui.clickable(line, com.masteryip.arkstudio.ui.Async.click(action));
        box.addView(line);
        return line;
    }

    private void grouped(LinearLayout box, int title, int n) {
        LinearLayout header = Ui.row(a);
        header.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 2));
        TextView text = Ui.label(a, a.getString(title), 11, Ui.muted(a), true);
        text.setAllCaps(true);
        text.setLetterSpacing(.06f);
        header.addView(text, Ui.lp(0, Ui.WRAP, 1));
        header.addView(Ui.label(a, Integer.toString(n), 11, Ui.text(a), true));
        box.addView(header);
    }

    private void link(String route) {
        WorkspaceMenu.open(a, route);
    }

    private void list(String label, String types, String statuses, String assignee) {
        Intent intent =
                NodeBrowserActivity.filteredMap(a, "homeRows", label)
                        .putExtra("types", types)
                        .putExtra("statuses", statuses)
                        .putExtra("assignees", assignee);
        a.startActivity(intent);
    }

    private void pipeline(JSONArray stages) {
        LinearLayout box =
                section(R.string.hp_pipeline, R.string.hp_map, () -> link(WebRoutes.MAP));
        int[] tones = {
            Ui.ok(a), Ui.accent(a), Ui.color(a, R.color.board_review), Ui.warn(a), Ui.border(a)
        };
        for (int i = 0; stages != null && i < stages.length(); i++) {
            JSONObject stage = stages.optJSONObject(i);
            if (stage == null) continue;
            String id = stage.optString("id"), label = Labels.of(a, id);
            String[] ids = {"capture", "plan", "evidence", "execute", "make", "share"};
            int[] labels = {
                R.string.hp_capture,
                R.string.hp_plan,
                R.string.hp_evidence,
                R.string.hp_execute,
                R.string.hp_make,
                R.string.hp_share
            };
            int[] icons = {
                R.drawable.ic_web_bulb,
                R.drawable.ic_web_route,
                R.drawable.ic_web_target,
                R.drawable.ic_pulse_tasks,
                R.drawable.ic_web_palette,
                R.drawable.ic_web_send
            };
            int icon = 0;
            for (int j = 0; j < ids.length; j++) {
                if (ids[j].equals(id)) {
                    label = a.getString(labels[j]);
                    icon = icons[j];
                    break;
                }
            }
            final String name = label;
            JSONArray kinds = stage.optJSONArray("types");
            java.util.ArrayList<String> types = new java.util.ArrayList<>();
            for (int j = 0; kinds != null && j < kinds.length(); j++) types.add(kinds.optString(j));
            int total = stage.optInt("count"), done = stage.optInt("done");
            LinearLayout line = Ui.row(a);
            line.setGravity(Gravity.CENTER_VERTICAL);
            line.setMinimumHeight(Ui.dp(a, 44));
            line.setPadding(Ui.dp(a, 6), 0, Ui.dp(a, 6), 0);
            TextView stageLabel = Ui.oneLine(Ui.label(a, label, 14, Ui.muted(a), true));
            if (icon != 0) {
                Drawable glyph = a.getDrawable(icon).mutate();
                glyph.setBounds(0, 0, Ui.dp(a, 14), Ui.dp(a, 14));
                glyph.setTint(Ui.muted(a));
                stageLabel.setCompoundDrawablesRelative(glyph, null, null, null);
                stageLabel.setCompoundDrawablePadding(Ui.dp(a, 6));
            }
            if (total == 0) stageLabel.setAlpha(.55f);
            line.addView(stageLabel, Ui.lp(0, Ui.WRAP, .42f));
            LinearLayout meter = Ui.row(a);
            meter.setBackground(Ui.rounded(tones[4], 0, a, 4));
            meter.setClipToOutline(true);
            line.addView(meter, Ui.lp(0, Ui.dp(a, 8), .58f));
            int used = 0;
            String[] states = {"done", "active", "review", "blocked"};
            for (int j = 0; j < states.length; j++) {
                int n = stage.optInt(states[j]);
                used += n;
                if (n > 0) {
                    View bar = new View(a);
                    bar.setBackgroundColor(tones[j]);
                    meter.addView(bar, Ui.lp(0, Ui.MATCH, n));
                }
            }
            if (total > used) meter.addView(new View(a), Ui.lp(0, Ui.MATCH, total - used));
            TextView count = Ui.label(a, done + "/" + total, 12, Ui.muted(a), false);
            count.setGravity(Gravity.END);
            if (total == 0) count.setAlpha(.55f);
            line.addView(count, Ui.lp(Ui.dp(a, 68), Ui.WRAP));
            Ui.clickable(line, v -> list(name, TextUtils.join(",", types), "", ""));
            box.addView(line);
        }
        SpannableStringBuilder key = new SpannableStringBuilder();
        int[] labels = {
            R.string.status_done,
            R.string.status_active,
            R.string.status_review,
            R.string.status_blocked,
            R.string.hp_other
        };
        for (int i = 0; i < labels.length; i++) {
            if (i > 0) key.append("   ");
            int dot = key.length();
            key.append("■ ").append(a.getString(labels[i]));
            key.setSpan(
                    new ForegroundColorSpan(tones[i]),
                    dot,
                    dot + 1,
                    Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        TextView legend = Ui.label(a, key, 11, Ui.muted(a), false);
        legend.setPadding(Ui.dp(a, 6), Ui.dp(a, 6), 0, 0);
        box.addView(legend);
    }

    private void team(JSONObject ov) {
        LinearLayout box =
                section(R.string.hp_team, R.string.hp_members, () -> link("#/settings/members"));
        LinearLayout header = Ui.row(a);
        box.addView(header);
        header.addView(new View(a), Ui.lp(0, 1, 1));
        for (int id :
                new int[] {
                    R.string.hp_open,
                    R.string.status_active,
                    R.string.hp_review,
                    R.string.hp_overdue
                }) {
            TextView heading = Ui.oneLine(Ui.label(a, a.getString(id), 10, Ui.muted(a), false));
            heading.setAllCaps(true);
            heading.setGravity(Gravity.END);
            header.addView(heading, Ui.lp(Ui.dp(a, 44), Ui.WRAP));
        }
        String me = ov.optString("me", a.session.user);
        JSONArray members = ov.optJSONArray("members");
        ArrayList<JSONObject> sorted = new ArrayList<>();
        for (int i = 0; members != null && i < members.length(); i++) {
            JSONObject member = members.optJSONObject(i);
            if (member != null) sorted.add(member);
        }
        sorted.sort(
                (left, right) -> {
                    boolean leftIsMe = me.equalsIgnoreCase(left.optString("username"));
                    boolean rightIsMe = me.equalsIgnoreCase(right.optString("username"));
                    int selfFirst = Boolean.compare(rightIsMe, leftIsMe);
                    return selfFirst != 0
                            ? selfFirst
                            : Integer.compare(right.optInt("open"), left.optInt("open"));
                });
        int n = Math.min(5, sorted.size());
        for (int i = 0; i < n; i++) {
            JSONObject m = sorted.get(i);
            String user = m.optString("username");
            member(
                    box,
                    me.equalsIgnoreCase(user) ? a.getString(R.string.hp_you, user) : user,
                    user,
                    m);
        }
        JSONObject un = ov.optJSONObject("unassigned");
        if (un != null && un.optInt("open") > 0) {
            member(box, a.getString(R.string.hp_unassigned), "none", un);
            n++;
        }
        if (n == 0) box.addView(Ui.small(a, a.getString(R.string.hp_team_empty)));
    }

    private void member(LinearLayout box, String label, String user, JSONObject data) {
        LinearLayout line = Ui.row(a);
        line.setGravity(Gravity.CENTER_VERTICAL);
        line.setMinimumHeight(Ui.dp(a, 44));
        if (!user.isEmpty() && people.containsKey(user)) {
            UserAvatar avatar = new UserAvatar(a,user,19);
            avatar.bind(user,people.get(user));
            line.addView(avatar,Ui.margins(a,Ui.dp(a,19),Ui.dp(a,19),0,0,5,0));
        }
        line.addView(Ui.oneLine(Ui.label(a, label, 13, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
        for (String k : new String[] {"open", "active", "review", "overdue"}) {
            int value = data.optInt(k);
            int tone = Ui.muted(a);
            if (k.equals("open")) tone = Ui.text(a);
            if (value > 0 && k.equals("review")) tone = Ui.warn(a);
            if (value > 0 && k.equals("overdue")) tone = Ui.danger(a);
            TextView count = Ui.label(a, Integer.toString(value), 14, tone, tone != Ui.muted(a));
            count.setGravity(Gravity.END);
            line.addView(count, Ui.lp(Ui.dp(a, 44), Ui.WRAP));
        }
        Ui.clickable(line, v -> list(label, "", OPEN, user));
        box.addView(line);
    }

    private void due(JSONObject ov, JSONObject support) {
        LinearLayout box =
                section(
                        R.string.hp_due,
                        R.string.hp_overdue,
                        () ->
                                a.startActivity(
                                        NodeBrowserActivity.filteredMap(
                                                a, "overdue", a.getString(R.string.hp_overdue))));
        JSONObject due = ov.optJSONObject("due"), blocked = ov.optJSONObject("blocked");
        int total =
                unitGroup(box, due, "overdue", "overdue_total", R.string.hp_overdue)
                        + unitGroup(box, due, "soon", "soon_total", R.string.hp_soon)
                        + unitGroup(box, blocked, "items", "total", R.string.hp_blocked);
        if (total == 0) box.addView(Ui.small(a, a.getString(R.string.hp_no_due)));
        JSONArray deadlines = support == null ? null : support.optJSONArray("deadlines");
        for (int i = 0; deadlines != null && i < Math.min(deadlines.length(), 3); i++) {
            JSONObject d = deadlines.optJSONObject(i);
            if (d == null) continue;
            String uid = d.optString("unit_uid", ""), session = d.optString("session", "");
            String labelText = d.optString("label", d.optString("title"));
            LinearLayout line = row(
                    box,
                    labelText,
                    d.optString("at", "").split("T")[0],
                    !uid.isEmpty()
                            ? () -> ReviewUi.openUnit(a, uid, "")
                            : !session.isEmpty()
                                    ? com.masteryip.arkstudio.ui.Async.start(a, RunActivity.intent(a, session, session))
                                    : null);
            try {
                if (!uid.isEmpty()) {
                    NodeMenu.attach(a, line, new JSONObject().put("uid", uid).put("title", labelText));
                } else if (!session.isEmpty()) {
                    SessionMenu.attach(a, line, new JSONObject().put("id", session).put("title", labelText),
                            null, true, a::refreshNow, a::refreshNow);
                }
            } catch (org.json.JSONException ignored) {}
        }
    }

    private int unitGroup(
            LinearLayout box, JSONObject data, String key, String count, int heading) {
        if (data == null || data.optInt(count) == 0) return 0;
        grouped(box, heading, data.optInt(count));
        JSONArray rows = data.optJSONArray(key);
        for (int i = 0; rows != null && i < Math.min(rows.length(), 3); i++) {
            JSONObject u = rows.optJSONObject(i);
            if (u == null) continue;
            LinearLayout line = row(
                    box,
                    u.optString("title"),
                    u.optString("uid"),
                    () -> ReviewUi.openUnit(a, u.optString("uid"), u.optString("type")));
            NodeMenu.attach(a, line, u);
        }
        return data.optInt(count);
    }

    private void research(JSONObject data) {
        if (data == null) return;
        LinearLayout box =
                section(R.string.hp_research, R.string.hp_map, () -> link(WebRoutes.MAP));
        JSONObject q = data.optJSONObject("questions"),
                c = data.optJSONObject("claims"),
                ex = data.optJSONObject("experiments");
        if ((q == null || q.optInt("total") == 0)
                && (c == null || c.optInt("total") == 0)
                && (ex == null || ex.optInt("total") == 0)) {
            box.addView(Ui.small(a, a.getString(R.string.hp_no_research)));
            return;
        }
        researchMetric(
                box, R.string.hp_questions, "question", q, q == null ? 0 : q.optInt("open"), OPEN);
        researchMetric(
                box, R.string.hp_claims, "claim", c, c == null ? 0 : c.optInt("supported"), "");
        JSONObject by = ex == null ? null : ex.optJSONObject("by_status");
        researchMetric(
                box,
                R.string.hp_experiments,
                "experiment",
                ex,
                by == null ? 0 : by.optInt("open") + by.optInt("active") + by.optInt("review"),
                "");
    }

    private void researchMetric(
            LinearLayout box, int title, String type, JSONObject data, int n, String state) {
        String label = a.getString(title);
        row(
                box,
                label,
                n + " / " + (data == null ? 0 : data.optInt("total")),
                () -> list(label, type, state, ""));
    }

    private String hostKind(String kind) {
        switch (kind) {
            case "ark":
                return a.getString(R.string.hp_host_server);
            case "gpu-server":
                return a.getString(R.string.hp_host_gpu);
            case "compute":
                return a.getString(R.string.hp_host_compute);
            default:
                return a.getString(R.string.hp_host_device);
        }
    }

    private void devices(JSONObject support) {
        LinearLayout box =
                section(R.string.hp_support, R.string.hp_runs, () -> link(WebRoutes.RUNS));
        if (support == null) {
            box.addView(Ui.small(a, a.getString(R.string.hp_unavailable)));
            return;
        }
        JSONObject agents = support.optJSONObject("agents");
        JSONArray sessions = agents == null ? null : agents.optJSONArray("sessions"),
                external = agents == null ? null : agents.optJSONArray("external");
        int shown = 0, active = 0;
        for (int i = 0; sessions != null && i < sessions.length(); i++) {
            JSONObject s = sessions.optJSONObject(i);
            if (s != null
                    && (com.masteryip.arkstudio.model.Transcript.isActive(s)
                            || s.optInt("approvals_pending") > 0
                            || "errored".equals(s.optString("status"))
                            || "conflict".equals(s.optString("status")))) active++;
        }
        grouped(box, R.string.hp_agents, active + (external == null ? 0 : external.length()));
        for (int i = 0; sessions != null && i < sessions.length() && shown < 4; i++) {
            JSONObject s = sessions.optJSONObject(i);
            if (s == null) continue;
            shown++;
            String id = s.optString("id"), label = s.optString("title", id);
            LinearLayout line = row(
                    box,
                    label,
                    Labels.of(a, s.optString("status")),
                    com.masteryip.arkstudio.ui.Async.start(a, RunActivity.intent(a, id, label)));
            SessionMenu.attach(a, line, s, null, true, a::refreshNow, a::refreshNow);
        }
        for (int i = 0; external != null && i < external.length() && shown < 4; i++) {
            JSONObject ext = external.optJSONObject(i);
            if (ext == null) continue;
            shown++;
            JSONObject live = ext.optJSONObject("live");
            String uid =
                    live == null
                            ? ext.optString("unit_uid")
                            : live.optString("unit_uid", ext.optString("unit_uid"));
            String id =
                    ext.optString(
                            "agent_session", live == null ? "" : live.optString("agent_session"));
            String extLabel = ext.optString("label", ext.optString("actor"));
            LinearLayout line = row(
                    box,
                    extLabel,
                    uid,
                    () -> {
                        if (!id.isEmpty()) a.startActivity(RunActivity.intent(a, id, id));
                        else if (!uid.isEmpty()) ReviewUi.openUnit(a, uid, "");
                        else link("#/settings/agents");
                    });
            ActionSheet.bindLongPress(line, () -> {
                ActionSheet.Builder sheet = ActionSheet.with(a).title(extLabel);
                if (!id.isEmpty()) {
                    sheet.add(ActionSheet.Item.of("open_session", a.getString(R.string.cm_open_session),
                            R.drawable.ic_web_external, 1,
                            com.masteryip.arkstudio.ui.Async.start(a, RunActivity.intent(a, id, extLabel))));
                }
                if (!uid.isEmpty()) {
                    sheet.add(ActionSheet.Item.of("open_unit", a.getString(R.string.ni_details),
                            R.drawable.ic_web_overview, 1,
                            () -> ReviewUi.openUnit(a, uid, "")));
                }
                String copyVal = !id.isEmpty() ? id : (!uid.isEmpty() ? uid : extLabel);
                if (!copyVal.isEmpty()) {
                    sheet.add(ActionSheet.Item.of("copy", a.getString(R.string.cm_copy_id),
                            R.drawable.ic_web_copy, 2, () -> {
                                ActionSheet.copyToClipboard(a, "Agent", copyVal);
                                a.toast(a.getString(R.string.cm_copied, copyVal));
                            }));
                }
                sheet.show();
            });
        }
        if (shown == 0)
            row(
                    box,
                    a.getString(R.string.hp_no_agents),
                    a.session.isReadOnly() ? "" : a.getString(R.string.hp_start_agent),
                    a.session.isReadOnly() ? null : () -> new SessionDialogs(a).launch());
        JSONArray hosts = support.optJSONArray("hosts");
        grouped(box, R.string.hp_hosts, hosts == null ? 0 : hosts.length());
        for (int i = 0; hosts != null && i < Math.min(hosts.length(), 3); i++) {
            JSONObject h = hosts.optJSONObject(i);
            if (h == null) continue;
            String hostId = h.optString("id");
            String hostLabel = h.optString("label", hostId);
            String hostState = h.optString("state");
            boolean hasGpu = h.optJSONObject("gpu") != null;
            LinearLayout line = row(
                    box,
                    hostLabel,
                    Labels.of(a, hostState) + " · " + hostKind(h.optString("kind")),
                    () -> link("#/execute/resources"));
            ActionSheet.bindLongPress(line, () -> {
                ActionSheet.Builder sheet = ActionSheet.with(a)
                        .pill(Labels.of(a, hostState), Ui.statusColor(a, hostState), Ui.statusSoft(a, hostState), false)
                        .title(hostLabel)
                        .subtitle(hostKind(h.optString("kind")));
                sheet.add(ActionSheet.Item.of("resources", a.getString(R.string.cm_open_resources),
                        R.drawable.ic_web_overview, 1, () -> link("#/execute/resources")));
                if (hasGpu) {
                    sheet.add(ActionSheet.Item.of("gpu", a.getString(R.string.cm_open_gpu),
                            R.drawable.ic_nav_gpu, 1, () -> link(WebRoutes.GPU)));
                }
                if (!hostId.isEmpty()) {
                    sheet.add(ActionSheet.Item.of("copy_host", a.getString(R.string.cm_copy_host_id),
                            R.drawable.ic_web_copy, 2, () -> {
                                ActionSheet.copyToClipboard(a, "Host", hostId);
                                a.toast(a.getString(R.string.cm_copied, hostId));
                            }));
                }
                sheet.show();
            });
        }
        if (hosts == null || hosts.length() == 0)
            row(
                    box,
                    a.getString(R.string.hp_no_hosts),
                    a.getString(R.string.hp_open_setup),
                    () -> link("#/settings/setupResources"));
        JSONObject gpu = support.optJSONObject("gpu");
        if (gpu == null) return;
        if (!gpu.optBoolean("configured") || gpu.optInt("servers") == 0) {
            box.addView(Ui.small(a, a.getString(R.string.hp_no_gpu)));
            return;
        }
        JSONObject jobs = gpu.optJSONObject("jobs");
        int running = jobs == null ? 0 : jobs.optInt("running") + jobs.optInt("starting"),
                queued = jobs == null ? 0 : jobs.optInt("queued") + jobs.optInt("pending");
        row(box, "GPU", a.getString(R.string.hp_jobs, running, queued), () -> link(WebRoutes.GPU));
    }
}
