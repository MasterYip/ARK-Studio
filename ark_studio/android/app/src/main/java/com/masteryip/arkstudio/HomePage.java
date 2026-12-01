package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.data.SessionStatus;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

/** Project overview: switcher, setup status, counts, Needs you, recent activity. */
final class HomePage extends ShellActivity.Page {
    HomePage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.nav_home);
    }

    @Override
    void load(boolean user) {
        ArkClient api = a.api;
        fetch(() -> {
            JSONObject boot = api.get("/api/bootstrap");
            JSONObject setup = null;
            try {
                setup = api.get("/api/skills/setup/state");
            } catch (ApiException ignored) {
                setup = null; // older servers or no setup skill
            }
            JSONObject status = null;
            try {
                status = api.get("/api/mobile/session");
            } catch (ApiException ignored) {
                status = null;
            }
            JSONObject overview = null;
            try {
                overview = api.get("/api/project/overview?graph_limit=32");
            } catch (ApiException error) {
                if (error.isSignedOut()) throw error;
                // Bootstrap still supplies counts on servers without the overview endpoint.
            }
            return new JSONObject[]{boot, setup, status, overview};
        }, result -> render(result[0], result[1], result[2], result[3]), this::failed);
    }

    private void render(JSONObject boot, JSONObject setup, JSONObject status, JSONObject dashboard) {
        AccountSession updated = SessionStatus.apply(a.session, status);
        if (!updated.metadataJson().toString().equals(a.session.metadataJson().toString())) {
            boolean contextChanged = !updated.projectId.equals(a.session.projectId)
                    || updated.isReadOnly() != a.session.isReadOnly() || !updated.user.equals(a.session.user);
            Accounts.update(a, updated);
            if (contextChanged) {
                a.sessionChanged(updated);
                return;
            }
            a.session = updated;
            a.updateSubtitle();
        }
        content.removeAllViews();
        JSONObject summary = boot.optJSONObject("summary");
        content.addView(projectCard(summary, dashboard == null ? null : dashboard.optJSONObject("graph")));
        content.addView(HomePulse.panel(a, dashboard, boot.optJSONObject("stats")));
        LinearLayout work = content;
        LinearLayout overview = content;
        if (a.getResources().getConfiguration().screenWidthDp >= 760) {
            LinearLayout panes = Ui.row(a);
            panes.setGravity(Gravity.TOP);
            work = Ui.column(a);
            overview = Ui.column(a);
            LinearLayout.LayoutParams main = Ui.lp(0, Ui.WRAP, 3);
            main.setMarginEnd(Ui.dp(a, 12));
            panes.addView(work, main);
            panes.addView(overview, Ui.lp(0, Ui.WRAP, 2));
            content.addView(panes);
        }
        LinearLayout inbox = Ui.card(a);
        work.addView(inbox);
        LinearLayout personal = NeedsSection.render(a, inbox, boot.optJSONArray("needs_you"), () -> load(true));
        String project = summary == null ? a.session.projectId : summary.optString("id", a.session.projectId);
        if (!project.isEmpty()) HomeMessages.load(a, personal, project);
        LinearLayout feed = Ui.card(a);
        overview.addView(feed);
        feed.addView(HomePulse.caption(a, R.string.recent_activity));
        JSONArray activity = boot.optJSONArray("activity");
        int shown = 0;
        for (int i = 0; activity != null && i < activity.length() && shown < 12; i++) {
            JSONObject item = activity.optJSONObject(i);
            if (item == null) continue;
            String action = item.optString("action");
            if (action.equals("link.create") || action.equals("link.delete")) continue;
            feed.addView(activityRow(item));
            shown++;
        }
        if (shown == 0) feed.addView(Ui.small(a, a.getString(R.string.no_activity)));
        if (setup != null) overview.addView(setupCard(setup));
        rendered();
    }

    private View projectCard(JSONObject summary, JSONObject graph) {
        FrameLayout frame = new FrameLayout(a);
        frame.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 14));
        frame.setClipToOutline(true);
        frame.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        frame.addView(new HomeGraphBackdrop(a, graph), new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        LinearLayout card = Ui.column(a);
        int pad = Ui.dp(a, 14);
        card.setPadding(pad, pad, pad, pad);
        LinearLayout kicker = Ui.row(a);
        View dot = new View(a);
        dot.setBackground(Ui.rounded(Ui.accent(a), 0, a, 6));
        kicker.addView(dot, Ui.margins(a, Ui.dp(a, 6), Ui.dp(a, 6), 0, 0, 6, 0));
        TextView label = HomePulse.caption(a, R.string.home_workspace);
        label.setTextColor(Ui.accent(a));
        kicker.addView(label);
        card.addView(kicker);
        String name = summary == null ? a.session.projectName : summary.optString("name", a.session.projectName);
        TextView title = Ui.label(a, name, 22, Ui.text(a), true);
        title.setLetterSpacing(-0.025f);
        card.addView(title, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
        String description = summary == null ? "" : ReviewUi.str(summary, "description");
        if (!description.isEmpty()) {
            TextView info = Ui.label(a, description, 14, Ui.muted(a), false);
            info.setMaxLines(2);
            info.setEllipsize(android.text.TextUtils.TruncateAt.END);
            card.addView(info, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        LinearLayout map = Ui.row(a);
        map.setMinimumHeight(Ui.dp(a, 44));
        map.setGravity(Gravity.CENTER);
        map.setBackground(Ui.rounded(Ui.accent(a), 0, a, 8));
        ImageView mapIcon = new ImageView(a);
        mapIcon.setImageResource(R.drawable.ic_web_map);
        int onAccent = Ui.color(a, R.color.ark_on_accent);
        mapIcon.setColorFilter(onAccent);
        map.addView(mapIcon, Ui.margins(a, Ui.dp(a, 14), Ui.dp(a, 14), 0, 0, 6, 0));
        map.addView(Ui.label(a, a.getString(R.string.home_map_action), 14, onAccent, true));
        Ui.clickable(map, v -> a.startActivity(NodeBrowserActivity.intent(a, WebRoutes.MAP)));
        card.addView(map, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
        frame.addView(card);
        return frame;
    }

    private View setupCard(JSONObject setup) {
        String state = setup.optString("state", "unset");
        LinearLayout card = Ui.card(a);
        LinearLayout row = Ui.row(a);
        row.addView(Ui.label(a, a.getString(R.string.setup_status), 15, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        boolean good = state.equals("confirmed") || state.equals("verified");
        row.addView(Ui.chip(a, Labels.of(a, state), good ? Ui.ok(a) : Ui.warn(a), good ? Ui.okSoft(a) : Ui.warnSoft(a)));
        card.addView(row);
        if (!good) {
            card.addView(Ui.small(a, a.getString(R.string.setup_hint)));
            Ui.clickable(card, v -> a.openWeb(WebRoutes.HOME));
        }
        return card;
    }

    private View activityRow(JSONObject item) {
        LinearLayout row = Ui.column(a);
        row.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 8));
        String title = ReviewUi.str(item, "unit_title");
        String action = Labels.of(a, item.optString("action", ""));
        TextView line = Ui.body(a, title.isEmpty() ? action : title);
        line.setMaxLines(2);
        line.setEllipsize(android.text.TextUtils.TruncateAt.END);
        row.addView(line);
        row.addView(Ui.oneLine(Ui.small(a, item.optString("actor", "") + " · " + action + " · "
                + Fmt.ago(a, item.optString("at")))));
        String uid = ReviewUi.str(item, "unit_uid");
        if (!uid.isEmpty()) {
            Ui.clickable(row, v -> ReviewUi.openUnit(a, uid, item.optString("unit_type")));
        }
        LinearLayout holder = Ui.column(a);
        holder.addView(row);
        holder.addView(Ui.divider(a));
        return holder;
    }

    // ----------------------------------------------------------- projects

    void openSwitcher() {
        ArkClient api = a.api;
        Async.run(a, () -> api.get("/api/mobile/session/projects"), result -> {
            if (api != a.api || a.isFinishing() || a.isDestroyed()) return;
            JSONArray projects = result.optJSONArray("projects");
            boolean switchable = result.optBoolean("switchable");
            if (!switchable || projects == null || projects.length() <= 1) {
                new AlertDialog.Builder(a)
                        .setTitle(R.string.switch_project)
                        .setMessage(switchable ? R.string.only_one_project : R.string.project_switch_unsupported)
                        .setPositiveButton(android.R.string.ok, null)
                        .show();
                return;
            }
            String[] names = new String[projects.length()];
            int checked = -1;
            for (int i = 0; i < projects.length(); i++) {
                JSONObject p = projects.optJSONObject(i);
                names[i] = p.optString("name") + "  (" + Labels.of(a, p.optString("permission")) + ")";
                if (p.optString("id").equals(result.optString("current"))) checked = i;
            }
            new AlertDialog.Builder(a)
                    .setTitle(R.string.switch_project)
                    .setSingleChoiceItems(names, checked, (d, which) -> {
                        d.dismiss();
                        switchTo(projects.optJSONObject(which));
                    })
                    .setNegativeButton(R.string.cancel, null)
                    .show();
        }, error -> {
            if (error.getStatus() == 404 || error.getStatus() == 403) {
                new AlertDialog.Builder(a).setTitle(R.string.switch_project)
                        .setMessage(R.string.project_switch_unsupported)
                        .setPositiveButton(android.R.string.ok, null).show();
            } else {
                a.toastError(error);
            }
        });
    }

    private void switchTo(JSONObject project) {
        ArkClient api = a.api;
        String id = project.optString("id");
        if (id.equals(a.session.projectId)) return;
        AlertDialog pending = new AlertDialog.Builder(a).setMessage(R.string.switching_project)
                .setCancelable(false).show();
        String devicePermission = a.session.permission;
        Async.run(a, () -> api.post("/api/mobile/session/project", new JSONObject()
                        .put("project_id", id)
                        .put("permission", devicePermission)),
                result -> {
                    pending.dismiss();
                    AccountSession updated = a.session.withProject(result.optString("project_id", id),
                            result.optString("project", project.optString("name")),
                            result.optString("permission", devicePermission),
                            result.optString("access", project.optString("permission")));
                    Accounts.update(a, updated);
                    a.sessionChanged(updated);
                    a.toast(a.getString(R.string.switched_project, updated.projectName));
                }, error -> {
                    pending.dismiss();
                    a.toastError(error);
                    load(true);
                });
    }
}
