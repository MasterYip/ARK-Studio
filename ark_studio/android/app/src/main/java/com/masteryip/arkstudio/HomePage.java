/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.view.Gravity;
import android.view.View;
import android.view.ViewTreeObserver;
import android.widget.LinearLayout;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.platform.HomePreview;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CompletionException;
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

    private static final java.util.concurrent.ExecutorService READS =
            java.util.concurrent.Executors.newFixedThreadPool(4);
    private String previous;
    private NeedsList inboxList;
    private int previewGeneration;
    private JSONObject bootstrapShown;
    private FrameLayout bootstrapCard;
    private HomeData pendingFull;

    private static boolean accessError(ApiException error) {
        return error.getStatus() == 401 || error.getStatus() == 403
                || "MOBILE_PROJECT_CHANGED".equals(error.getCode())
                || "NO_PROJECT_ACCESS".equals(error.getCode());
    }

    private static CompletableFuture<JSONObject> optional(ArkClient api, String path) {
        return CompletableFuture.supplyAsync(() -> {
            try { return api.get(path); }
            catch (ApiException e) {
                if (accessError(e)) throw new CompletionException(e);
                return null;
            }
        }, READS);
    }

    private static class HomeData {
        final AccountSession verified;
        JSONObject boot, setup, dashboard, support;
        String signature;
        HomeData(AccountSession verified) { this.verified = verified; }
    }

    static String signature(JSONObject boot, JSONObject setup, JSONObject dashboard, JSONObject support, long minute) {
        JSONArray fields = new JSONArray().put(minute);
        for (String name : new String[]{"summary","stats","needs_you","activity","users"})
            fields.put(boot.opt(name));
        fields.put(setup);
        if (dashboard != null)
            for (String name : new String[]{"graph","kpis","days","stages","members","unassigned","due","blocked","research","runtime_pulse"})
                fields.put(dashboard.opt(name));
        if (support != null)
            for (String name : new String[]{"agents","hosts","gpu","deadlines"})
                fields.put(support.opt(name));
        return fields.toString();
    }

    @Override void hide() {
        com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
        super.hide();
    }

    @Override void invalidate() {
        com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
        super.invalidate();
        previous = null;
        inboxList = null;
        bootstrapShown = null;
        bootstrapCard = null;
        pendingFull = null;
        previewGeneration++;
    }

    @Override void load(boolean user) {
        if (user) com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
        if (pendingFull != null) {
            if (!user) return;
            pendingFull = null;
            previewGeneration++;
        }
        ArkClient api = a.api;
        AccountSession account = a.session;
        boolean initial = !loaded;
        int generation = previewGeneration;
        fetch(() -> {
            // An unscoped live read also detects a device switched to a different project elsewhere.
            JSONObject identity = new ArkClient(account.serverUrl, account.token).getFresh("/api/mobile/session");
            AccountSession verified = HomePreview.verified(account, identity);
            HomeData data = new HomeData(verified);
            if (!HomePreview.sameScope(account, verified)) return data;
            if (initial) READS.execute(() -> {
                JSONObject preview = HomePreview.read(a, verified);
                if (preview == null) return;
                a.runOnUiThread(() -> {
                    if (!mayShowSummary(generation, verified) || bootstrapShown != null) return;
                    content.removeAllViews();
                    content.addView(projectCard(preview.optJSONObject("summary"),null));
                    JSONObject cachedMetrics = preview.optJSONObject("metrics");
                    HomePulseModel cachedPulse = HomePulseModel.fromOverview(cachedMetrics);
                    if (cachedPulse != null) {
                        content.addView(new HomeCommandStrip(a, cachedPulse, cachedMetrics,
                                preview.optJSONObject("stats"), false, null));
                    } else {
                        content.addView(HomePulse.panel(a, cachedMetrics, preview.optJSONObject("stats")));
                    }
                });
            });
            CompletableFuture<JSONObject> setup = optional(api, "/api/skills/setup/state");
            CompletableFuture<JSONObject> support = optional(api, "/api/project/support");
            try {
                data.boot = api.get("/api/bootstrap");
                if (initial) a.runOnUiThread(() -> showBootstrap(generation, verified, data.boot));
                JSONObject profile = data.boot.optJSONObject("profile");
                JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
                JSONObject filter = prefs == null ? null : prefs.optJSONObject("home_filter");
                if (filter != null && filter.optJSONObject(account.projectId) != null)
                    filter = filter.optJSONObject(account.projectId);
                int requested = filter == null ? 32 : filter.optInt("limit", 500);
                int limit = requested == 0 ? 1000 : Math.min(1000, requested);
                data.dashboard = optional(api, PulseWindowStore.overviewPath(limit, PulseWindowStore.currentScope(a))).join();
                data.setup = setup.join();
                data.support = support.join();
                data.signature = signature(data.boot, data.setup, data.dashboard, data.support,
                        System.currentTimeMillis() / 60000L);
                return data;
            } catch (CompletionException e) {
                if (e.getCause() instanceof ApiException) throw (ApiException)e.getCause();
                throw e;
            }
        }, data -> {
            if (!HomePreview.sameScope(a.session, account)) return;
            if (!HomePreview.sameScope(account, data.verified)) {
                ArkClient.clearReadCache();
                HomePreview.clear(a);
                Accounts.update(a, data.verified);
                a.sessionChanged(data.verified);
                return;
            }
            if (!a.session.projectName.equals(data.verified.projectName)) {
                Accounts.update(a, data.verified);
                a.session = data.verified;
                a.updateSubtitle();
            }
            if (loaded && data.signature.equals(previous) && inboxList != null) {
                inboxList.refresh(user);
                rendered();
                return;
            }
            if (initial && bootstrapShown == data.boot && content.isShown()) {
                // Let the lightweight, verified summary reach the screen before building
                // all the dashboard views, even when both network callbacks arrive together.
                pendingFull = data;
                ViewTreeObserver observer = content.getViewTreeObserver();
                observer.addOnPreDrawListener(new ViewTreeObserver.OnPreDrawListener() {
                    @Override public boolean onPreDraw() {
                        ViewTreeObserver current = observer.isAlive() ? observer : content.getViewTreeObserver();
                        if (current.isAlive()) current.removeOnPreDrawListener(this);
                        content.post(() -> {
                            if (pendingFull != data) return;
                            pendingFull = null;
                            if (content.isShown() && mayShowSummary(generation, data.verified))
                                finishHome(data);
                        });
                        return true;
                    }
                });
                content.invalidate();
            } else {
                finishHome(data);
            }
        }, error -> {
            if (!HomePreview.sameScope(a.session, account)) return;
            previewGeneration++;
            bootstrapShown = null;
            bootstrapCard = null;
            if (accessError(error)) {
                ArkClient.clearReadCache();
                HomePreview.clear(a);
                invalidate();
            }
            failed(error);
        });
    }

    private void finishHome(HomeData data) {
        render(data.boot, data.setup, data.dashboard, data.support);
        previous = data.signature;
        HomePreview.save(a, data.verified, data.boot, data.dashboard);
    }

    private boolean mayShowSummary(int generation, AccountSession verified) {
        return !a.isFinishing() && !a.isDestroyed() && !loaded && generation == previewGeneration
                && HomePreview.sameScope(a.session, verified);
    }

    private void showBootstrap(int generation, AccountSession verified, JSONObject boot) {
        if (!mayShowSummary(generation, verified)) return;
        bootstrapShown = boot;
        bootstrapCard = projectCard(boot.optJSONObject("summary"), null);
        content.removeAllViews();
        content.addView(bootstrapCard);
        JSONObject stats = boot.optJSONObject("stats");
        if (stats != null && stats.has("total")) {
            String counts = a.getString(R.string.simple_search_tab_nodes) + "  " + stats.optInt("total");
            if (stats.has("links")) counts += "   ·   " + a.getString(R.string.wi_links_found, stats.optInt("links"));
            TextView label = Ui.small(a, counts);
            content.addView(label, Ui.margins(a, Ui.MATCH, Ui.WRAP, 8, 4, 8, 4));
        }
    }

    private void render(JSONObject boot, JSONObject setup, JSONObject dashboard, JSONObject support) {
        JSONObject graph = dashboard == null ? null : dashboard.optJSONObject("graph");
        if (bootstrapShown == boot && bootstrapCard != null && content.getChildAt(0) == bootstrapCard) {
            if (content.getChildCount() > 1) content.removeViews(1, content.getChildCount() - 1);
            if (graph != null) {
                bootstrapCard.removeViewAt(0);
                bootstrapCard.addView(new HomeGraphBackdrop(a, graph), 0, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            }
        } else {
            content.removeAllViews();
            content.addView(projectCard(boot.optJSONObject("summary"), graph));
        }
        bootstrapShown = null;
        bootstrapCard = null;
        HomePulseModel pulse = HomePulseModel.fromOverview(dashboard);
        final LinearLayout[] inboxRef = new LinearLayout[1];
        final HomeCommandStrip[] stripRef = new HomeCommandStrip[1];
        if (pulse != null) {
            HomeCommandStrip strip = new HomeCommandStrip(a, pulse, dashboard, boot.optJSONObject("stats"), false, kind -> {
                if (inboxList != null) inboxList.selectKind(kind);
                if (inboxRef[0] != null) scrollToChild(inboxRef[0]);
            });
            stripRef[0] = strip;
            content.addView(strip);
            content.addView(new HomeMonitorDeck(a, pulse));
        } else {
            content.addView(HomePulse.panel(a, dashboard, boot.optJSONObject("stats")));
        }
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
        inboxRef[0] = inbox;
        work.addView(inbox);
        inboxList = NeedsSection.render(a, inbox, boot.optJSONArray("needs_you"), () -> load(true),
                (entries, hasLiveSessions, tot, unseen) -> {
                    if (stripRef[0] != null && pulse != null) {
                        stripRef[0].updateNeeds(pulse.needs.reconcile(entries, hasLiveSessions));
                    }
                });
        HomeOverviewPanels.append(a, overview, dashboard, support, boot.optJSONArray("users"), pulse != null);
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

    private void scrollToChild(View target) {
        scroll.post(() -> {
            int y = 0;
            View cur = target;
            while (cur != null && cur != content) {
                y += cur.getTop();
                android.view.ViewParent p = cur.getParent();
                cur = p instanceof View ? (View) p : null;
            }
            scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(a, 8)));
        });
    }

    private void addHeroAction(LinearLayout row, int label, Runnable onClick) {
        android.widget.Button action = Ui.button(a, a.getString(label), false, false);
        action.setOnClickListener(Async.click(onClick));
        row.addView(action);
    }

    private void editProject(String title, String description) {
        LinearLayout form = Ui.column(a);
        android.widget.EditText name = Ui.input(a, a.getString(R.string.prefs_name), android.text.InputType.TYPE_CLASS_TEXT);
        android.widget.EditText desc = Ui.multiline(a, a.getString(R.string.prefs_description));
        name.setText(title);
        desc.setText(description);
        form.addView(name);
        form.addView(desc);
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.home_edit_project).setView(form)
                .setNegativeButton(android.R.string.cancel, null).setPositiveButton(R.string.oe_save, null).show();
        android.widget.Button save = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        save.setOnClickListener(v -> {
            String nextName = name.getText().toString().trim();
            String nextDesc = desc.getText().toString().trim();
            if (nextName.isEmpty()) { name.setError(a.getString(R.string.prefs_name)); return; }
            save.setEnabled(false);
            Async.run(a, Async.patchKv(a.api, "/api/project", "name", nextName, "description", nextDesc), result -> {
                dialog.dismiss();
                a.refreshNow();
            }, Async.enableOnFail(save, a));
        });
    }

    private FrameLayout projectCard(JSONObject summary, JSONObject graph) {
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
        map.setBackground(Ui.rounded(Ui.primaryBtn(a), 0, a, 8));
        ImageView mapIcon = new ImageView(a);
        mapIcon.setImageResource(R.drawable.ic_web_map);
        int onAccent = Ui.color(a, R.color.ark_on_accent);
        mapIcon.setColorFilter(onAccent);
        map.addView(mapIcon, Ui.margins(a, Ui.dp(a, 14), Ui.dp(a, 14), 0, 0, 6, 0));
        map.addView(Ui.label(a, a.getString(R.string.home_map_action), 14, onAccent, true));
        Ui.clickable(map, Async.startClick(a, WorkspaceMapActivity.open(a)));
        card.addView(map, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
        if (a.getResources().getConfiguration().screenWidthDp > 760 && !a.session.isReadOnly()) {
            LinearLayout actions = Ui.row(a);
            addHeroAction(actions, R.string.home_edit_project, () -> editProject(name, description));
            addHeroAction(actions, R.string.rs_capture, () -> WorkspaceForms.create(a, "idea", Links.refreshRun(a)));
            card.addView(actions);
        }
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
            Ui.clickable(card, Async.startClick(a, WorkspaceSettingsActivity.intent(a,"#/settings?settings=setup")));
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
            Ui.clickable(row, ReviewUi.openUnitClick(a, uid, item.optString("unit_type")));
            try {
                JSONObject unitStub = new JSONObject()
                        .put("uid", uid)
                        .put("title", title.isEmpty() ? uid : title)
                        .put("type", item.optString("unit_type", ""));
                NodeMenu.attach(a, row, unitStub);
            } catch (org.json.JSONException ignored) {
                // Non-null literal keys never throw.
            }
        }
        LinearLayout holder = Ui.column(a);
        holder.addView(row);
        holder.addView(Ui.divider(a));
        return holder;
    }

    // ----------------------------------------------------------- projects

    void openSwitcher() {
        new ProjectPicker(a, this::switchTo).show(false);
    }

    void manageProjects() {
        new ProjectPicker(a, this::switchTo).show(true);
    }

    private void switchTo(JSONObject project) {
        switchProject(a, project, a::sessionChanged);
    }

    static void switchProject(BaseActivity a, JSONObject project, java.util.function.Consumer<AccountSession> onSwitch) {
        ArkClient api = a.api;
        String id = project.optString("id");
        if (id.equals(a.session.projectId)) return;
        AlertDialog pending = new ArkDialogs.Platform(a).setMessage(R.string.switching_project)
                .setCancelable(false).show();
        String devicePermission = a.session.permission;
        Async.run(a, Async.postKv(api, "/api/mobile/session/project",
                        "project_id", id, "permission", devicePermission),
                result -> {
                    pending.dismiss();
                    AccountSession updated = a.session.withProject(result.optString("project_id", id),
                            result.optString("project", project.optString("name")),
                            result.optString("permission", devicePermission),
                            result.optString("access", project.optString("permission")));
                    Accounts.update(a, updated);
                    onSwitch.accept(updated);
                    a.toast(a.getString(R.string.switched_project, updated.projectName));
                }, error -> {
                    pending.dismiss();
                    a.toastError(error);
                    a.reload();
                });
    }
}
