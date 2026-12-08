/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Typeface;
import android.os.Bundle;
import android.text.TextUtils;
import android.view.View;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import androidx.lifecycle.Lifecycle;
import androidx.lifecycle.LifecycleEventObserver;
import com.masteryip.arkstudio.model.GpuOwnership;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.Set;

/**
 * GPU servers and queue (read-only on phones: the server keeps queue submit and cancel off the
 * paired-device allow-list). Owned share is highlighted with the web's {@code gpuOwnership} rules.
 */
final class GpuPage extends ShellActivity.Page {
    private static final int MAX_TITLE_BATCH = 50;
    private final LinearLayout frame;
    private final FrameLayout stack;
    private final TextView notice;
    private boolean active, painted, enriching;
    private int scope;
    private long dashboardSeq;
    private JSONObject applied;
    private ForceSurface surface;
    private boolean details;
    private final java.util.Map<String, JSONObject> taskNames = new java.util.HashMap<>();
    private boolean occupiedOnly;
    private int category;
    private JSONObject latest;
    private final Set<String> expandedJobs = new HashSet<>();

    GpuPage(ShellActivity activity) {
        super(activity);
        frame = Ui.column(activity);
        notice = Ui.small(activity, "");
        notice.setPadding(Ui.dp(a, 12), Ui.dp(a, 6), Ui.dp(a, 12), Ui.dp(a, 6));
        Ui.clickable(notice, v -> load(true));
        notice.setVisibility(View.GONE);
        frame.addView(notice);
        stack = new FrameLayout(activity);
        stack.addView(refresher, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        frame.addView(stack, Ui.lp(Ui.MATCH, 0, 1));
        activity.getLifecycle().addObserver((LifecycleEventObserver) (owner, event) -> {
            if (event == Lifecycle.Event.ON_DESTROY) releaseSurface();
        });
        if (activity.session != null)
            occupiedOnly =
                    activity.getSharedPreferences("gpu_filters", 0).getBoolean(filterKey(), false);
    }

    private String filterKey() {
        return new JSONArray()
                .put(a.session.serverUrl)
                .put(a.session.user)
                .put(a.session.projectId)
                .toString();
    }

    @Override
    void saveState(Bundle state) {
        super.saveState(state);
        state.putInt("gpuJobCategory", category);
        state.putBoolean("gpuDetails", details);
        state.putStringArrayList("expandedJobs", new ArrayList<>(expandedJobs));
    }

    @Override
    void restoreState(Bundle state) {
        super.restoreState(state);
        category = state.getInt("gpuJobCategory", 0);
        details = state.getBoolean("gpuDetails");
        ArrayList<String> ids = state.getStringArrayList("expandedJobs");
        if (ids != null) expandedJobs.addAll(ids);
    }

    @Override
    void invalidate() {
        super.invalidate();
        releaseSurface();
        scope++;
        enriching = false;
        details = false;
        notice.setVisibility(View.GONE);
        refresher.setVisibility(View.VISIBLE);
        taskNames.clear();
        expandedJobs.clear();
        latest = null;
        category = 0;
        if (a.session != null)
            occupiedOnly = a.getSharedPreferences("gpu_filters", 0).getBoolean(filterKey(), false);
    }

    @Override
    View view() {
        return frame;
    }

    private void releaseSurface() {
        if (surface != null) surface.release();
        surface = null;
        painted = false;
        applied = null;
    }

    @Override
    void hide() {
        active = false;
        super.hide();
    }

    @Override
    void show() {
        active = true;
        if (latest != null && (details || applied != latest || (!painted && content.getChildCount() == 0)))
            render(latest);
        super.show();
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.nav_gpu);
    }

    @Override
    long periodMs() {
        return 15000;
    }

    @Override
    void load(boolean user) {
        if (a.session == null) return;
        // A dashboard read includes scoped SSH probes (up to 30s per host, in batches).
        ArkClient client = Accounts.client(a.session).withTimeouts(8000, 120000);
        fetch(() -> client.getFresh("/api/gpu/dashboard"), dash -> {
            notice.setVisibility(View.GONE);
            render(dash);
            enrichTitles(dash);
        }, this::dashboardFailed);
    }

    private void dashboardFailed(ApiException error) {
        refresher.setRefreshing(false);
        if (latest != null && GpuDashboardModel.canKeepSnapshot(error)) {
            notice.setText(a.getString(R.string.gpu_refresh_failed, error.getMessage()));
            notice.setVisibility(View.VISIBLE);
            if (surface != null) sendRefreshError(error);
            return;
        }
        // A revoked session, removed scope or a disabled GPU configuration must not retain old cards.
        invalidate();
        if (error.isSignedOut()) {
            a.signedOut();
            return;
        }
        content.addView(Ui.heading(a, a.getString(R.string.gpu_unavailable)));
        content.addView(Ui.body(a, error.getMessage()));
        Button retry = Ui.button(a, a.getString(R.string.retry), false, false);
        retry.setOnClickListener(v -> {
            loading();
            load(true);
        });
        content.addView(retry);
    }

    /** Titles are optional. Publish the probe first, then resolve only jobs visible in its queue. */
    private void enrichTitles(JSONObject dashboard) {
        if (enriching || dashboard == null) return;
        java.util.Set<String> allIds = GpuDashboardModel.queueTasks(dashboard.optJSONArray("jobs"));
        taskNames.keySet().retainAll(allIds);
        allIds.removeAll(taskNames.keySet());
        if (allIds.isEmpty()) return;
        java.util.List<String> batch = new ArrayList<>();
        for (String id : allIds) {
            batch.add(id);
            if (batch.size() >= MAX_TITLE_BATCH) break;
        }
        Set<String> wanted = new HashSet<>(batch);
        enriching = true;
        int expectedScope = scope;
        ArkClient api = a.api;
        Async.run(a, () -> api.get("/api/units/batch?units=" + ArkClient.enc(String.join(",", batch))), data -> {
            if (expectedScope != scope) return;
            enriching = false;
            for (JSONObject unit : SessionThread.objects(data.optJSONArray("units"))) {
                String uid = value(unit, "uid");
                String id = value(unit, "id");
                if (wanted.contains(uid)) taskNames.put(uid, unit);
                if (wanted.contains(id)) taskNames.put(id, unit);
            }
            if (active && !details && surface != null && latest != null) sendDashboard();
        }, error -> {
            if (expectedScope != scope) return;
            enriching = false;
            if (error.isSignedOut()) dashboardFailed(error);
        });
    }

    private JSONObject dashboardPayload(String refreshErrorMessage) {
        JSONObject payload = new JSONObject();
        try {
            JSONArray tasks = new JSONArray();
            Set<String> seen = new HashSet<>();
            for (JSONObject unit : taskNames.values()) {
                String key = value(unit, "uid");
                if (key.isEmpty()) key = value(unit, "id");
                if (!key.isEmpty() && !seen.add(key)) continue;
                tasks.put(new JSONObject().put("uid", unit.opt("uid")).put("id", unit.opt("id"))
                        .put("title", unit.opt("title")).put("status", unit.opt("status")));
            }
            payload.put("gpuDashboard", latest)
                    .put("tasks", tasks)
                    .put("occupiedOnly", occupiedOnly)
                    .put("seq", ++dashboardSeq);
            if (refreshErrorMessage != null && !refreshErrorMessage.isEmpty())
                payload.put("gpuRefreshError", refreshErrorMessage);
        } catch (org.json.JSONException err) { throw new IllegalStateException(err); }
        return payload;
    }

    private void sendDashboard() {
        if (surface == null || latest == null) return;
        surface.render(dashboardPayload(null));
        applied = latest;
    }

    private void sendRefreshError(ApiException error) {
        if (surface == null || latest == null || error == null) return;
        surface.render(dashboardPayload(error.getMessage()));
    }

    private void render(JSONObject dash) {
        latest = dash;
        refresher.setRefreshing(false);
        a.setTopRefreshSpinning(false);
        if (!active || dash == null) return;
        if (!details) {
            if (!painted) drawSnapshot(dash);
            if (surface == null) {
                surface = new ForceSurface(a, this::onGpuAction, true);
                // Keep the native list accessible until the packaged renderer acknowledges painting.
                surface.setVisibility(View.INVISIBLE);
                stack.addView(surface, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            }
            sendDashboard();
            if (painted) showSurface();
            rendered();
            return;
        }
        if (surface != null) surface.setVisibility(View.INVISIBLE);
        drawSnapshot(dash);
        rendered();
    }

    private void showSurface() {
        if (surface == null || details) return;
        surface.setVisibility(View.VISIBLE);
        refresher.setVisibility(View.GONE);
    }

    private void drawSnapshot(JSONObject dash) {
        refresher.setVisibility(View.VISIBLE);
        content.removeAllViews();
        if (details) {
            Button dashboard = Ui.button(a, a.getString(R.string.nav_gpu), false, false);
            dashboard.setOnClickListener(v -> { details = false; if (latest != null) render(latest); });
            content.addView(dashboard);
        }
        JSONObject probe = dash.optJSONObject("probe");
        JSONArray servers = probe == null ? null : probe.optJSONArray("servers");
        JSONArray jobs = dash.optJSONArray("jobs");
        String checked = value(dash, "checked_at");
        if (!checked.isEmpty())
            content.addView(Ui.small(a, a.getString(R.string.gpu_checked, Fmt.ago(a, checked))));
        LinearLayout legend = Ui.row(a);
        legend.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 4));
        legend.addView(
                Ui.chip(a, a.getString(R.string.gpu_owned_legend), Ui.accent(a), Ui.accentSoft(a)));
        content.addView(legend);
        int occupied = 0;
        for (JSONObject server : SessionThread.objects(servers))
            if (GpuDashboardModel.occupied(server, jobs)) occupied++;
        Button occupancy =
                Ui.button(
                        a,
                        a.getString(
                                occupiedOnly ? R.string.gpu_show_all : R.string.gpu_occupied_only,
                                occupied),
                        false,
                        false);
        occupancy.setOnClickListener(
                v -> {
                    occupiedOnly = !occupiedOnly;
                    a.getSharedPreferences("gpu_filters", 0)
                            .edit()
                            .putBoolean(filterKey(), occupiedOnly)
                            .apply();
                    if (latest != null) render(latest);
                });
        content.addView(occupancy);
        int shown = 0;
        for (int i = 0; servers != null && i < servers.length(); i++) {
            JSONObject server = servers.optJSONObject(i);
            if (server == null || (occupiedOnly && !GpuDashboardModel.occupied(server, jobs)))
                continue;
            content.addView(serverCard(server, jobs));
            shown++;
        }
        if (shown == 0)
            content.addView(
                    Ui.small(
                            a,
                            a.getString(
                                    occupiedOnly
                                            ? R.string.gpu_no_occupancy
                                            : R.string.gpu_no_servers)));
        if ((servers == null || servers.length() == 0) && dash.has("registration")) {
            Button setup = Ui.button(a, a.getString(R.string.shell_resources), false, false);
            setup.setOnClickListener(
                    v -> a.startActivity(WorkspaceToolsActivity.intent(a, "#/execute/resources")));
            content.addView(setup);
        }
        if (!details) {
            Button queue = Ui.button(a, a.getString(R.string.gpu_queue), false, false);
            queue.setOnClickListener(v -> { details = true; if (latest != null) render(latest); });
            content.addView(queue);
            return;
        }
        content.addView(Ui.heading(a, a.getString(R.string.gpu_queue)));
        int[] labels = {
            R.string.gpu_all_jobs,
            R.string.gpu_waiting_jobs,
            R.string.gpu_active_jobs,
            R.string.gpu_ended_jobs
        };
        int[] counts = new int[labels.length];
        for (JSONObject job : SessionThread.objects(jobs)) {
            counts[0]++;
            counts[GpuDashboardModel.category(job)]++;
        }
        Button filter =
                Ui.button(
                        a, a.getString(labels[category]) + " · " + counts[category], false, false);
        filter.setOnClickListener(
                v -> {
                    String[] options = new String[labels.length];
                    for (int i = 0; i < labels.length; i++)
                        options[i] = a.getString(labels[i]) + " · " + counts[i];
                    ActionSheet.choose(
                            a,
                            R.string.gpu_queue,
                            options,
                            category,
                            i -> {
                                category = i;
                                render(latest);
                            });
                });
        content.addView(filter);
        int queued = 0;
        for (int i = 0; jobs != null && i < jobs.length(); i++) {
            JSONObject job = jobs.optJSONObject(i);
            if (job == null || (category != 0 && category != GpuDashboardModel.category(job)))
                continue;
            content.addView(jobRow(job));
            queued++;
        }
        if (queued == 0) content.addView(Ui.small(a, a.getString(R.string.gpu_queue_empty)));
        TextView note = Ui.small(a, a.getString(R.string.gpu_read_only_note));
        note.setPadding(0, Ui.dp(a, 12), 0, 0);
        content.addView(note);
        rendered();
    }

    private void onGpuAction(JSONObject event) {
        switch (event.optString("type")) {
            case "gpuPainted":
                painted = true;
                showSurface();
                break;
            case "gpuRefresh":
                load(true);
                break;
            case "gpuOccupied":
                occupiedOnly = event.optBoolean("on");
                a.getSharedPreferences("gpu_filters", 0)
                        .edit()
                        .putBoolean(filterKey(), occupiedOnly)
                        .apply();
                break;
            case "gpuDetails":
                details = true;
                if (latest != null) render(latest);
                break;
            case "gpuConnection":
                showConnection(event.optString("server"), event.optString("kind"));
                break;
            case "checks":
                TaskBoardActions.graphChecks(a);
                break;
            case "newTask":
                if (!a.session.isReadOnly()) TaskBoardActions.newTask(a);
                break;
            case "launch":
                if (!a.session.isReadOnly()) new SessionDialogs(a).launch();
                break;
            case "setup":
                WorkspaceMenu.open(a, "#/settings/setupResources");
                break;
            case "error":
                releaseSurface();
                if (latest != null) drawSnapshot(latest);
                break;
            default:
                break;
        }
    }

    private void showConnection(String name, String kind) {
        JSONObject probe = latest == null ? null : latest.optJSONObject("probe");
        if (probe == null || !("ssh".equals(kind) || "editor".equals(kind))) return;
        for (JSONObject row : SessionThread.objects(probe.optJSONArray("servers"))) {
            if (!name.equals(value(row, "server"))) continue;
            String host = value(row, "host"), user = value(row, "user");
            int port = row.optInt("port", 22);
            if (!host.matches("[a-zA-Z0-9][a-zA-Z0-9.:_-]*")
                    || !user.matches("[a-zA-Z0-9._-]*")
                    || port < 1
                    || port > 65535) return;
            String target = user.isEmpty() ? host : user + "@" + host;
            String alias =
                    "ark-"
                            + name.toLowerCase(java.util.Locale.ROOT)
                                    .replaceAll("[^a-z0-9.-]+", "-");
            String snippet =
                    "Host "
                            + alias
                            + "\n  HostName "
                            + host
                            + "\n  Port "
                            + port
                            + (user.isEmpty() ? "" : "\n  User " + user);
            String command =
                    "ssh".equals(kind)
                            ? "ssh -p " + port + " " + target
                            : snippet + "\n\ncode --remote ssh-remote+" + alias + " ~";
            new ArkDialogs.Platform(a)
                    .setTitle(name)
                    .setMessage(command)
                    .setPositiveButton(
                            android.R.string.copy,
                            (dialog, which) -> {
                                android.content.ClipboardManager clipboard =
                                        (android.content.ClipboardManager)
                                                a.getSystemService(
                                                        android.content.Context.CLIPBOARD_SERVICE);
                                if (clipboard != null)
                                    clipboard.setPrimaryClip(
                                            android.content.ClipData.newPlainText(name, command));
                            })
                    .setNegativeButton(android.R.string.cancel, null)
                    .show();
            return;
        }
    }

    private View serverCard(JSONObject server, JSONArray jobs) {
        LinearLayout card = Ui.card(a);
        LinearLayout head = Ui.row(a);
        String serverName = value(server, "server");
        if (serverName.isEmpty()) serverName = value(server, "host");
        head.addView(
                Ui.oneLine(
                        Ui.label(
                                a,
                                serverName,
                                16,
                                Ui.text(a),
                                true)),
                Ui.lp(0, Ui.WRAP, 1));
        boolean ok = server.optBoolean("ok");
        head.addView(
                Ui.chip(
                        a,
                        a.getString(ok ? R.string.gpu_online : R.string.gpu_offline),
                        ok ? Ui.ok(a) : Ui.danger(a),
                        ok ? Ui.okSoft(a) : Ui.dangerSoft(a)));
        card.addView(head);
        if (!ok) {
            String error = GpuDashboardModel.serverError(server);
            if (!error.isEmpty()) card.addView(Ui.small(a, error));
            return card;
        }
        JSONObject system = server.optJSONObject("system");
        JSONArray processes = system == null ? null : system.optJSONArray("processes");
        boolean pmon = system != null && system.optBoolean("process_util_available");
        // Jobs for this server only, as in the web view.
        JSONArray serverJobs = GpuDashboardModel.serverJobs(value(server, "server"), jobs);
        double cpu =
                system == null
                        ? Double.NaN
                        : system.optDouble("cpu_percent", system.optDouble("cpu_load_pct"));
        double ram = system == null ? 0 : system.optDouble("memory_total_mb", 0);
        double usedRam = system == null ? 0 : system.optDouble("memory_used_mb", 0);
        card.addView(meter("CPU", cpu, 0, Double.isFinite(cpu) ? Fmt.pct(cpu) : "—"));
        card.addView(
                meter(
                        "RAM",
                        ram > 0 ? 100 * usedRam / ram : 0,
                        0,
                        ram > 0 ? Fmt.mb(usedRam) + " / " + Fmt.mb(ram) : "—"));
        LinearLayout row = null;
        int column = 0;
        java.util.List<JSONObject> gpus = SessionThread.objects(server.optJSONArray("gpus"));
        for (JSONObject gpu : gpus) {
            if (column == 0) {
                row = Ui.row(a);
                row.setBaselineAligned(false);
                card.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
            }
            LinearLayout.LayoutParams cell = Ui.lp(0, Ui.WRAP, 1);
            if (column == 1) cell.leftMargin = Ui.dp(a, 6);
            row.addView(gpuTile(gpu, processes, serverJobs, pmon), cell);
            column = 1 - column;
        }
        if (column == 1) {
            LinearLayout.LayoutParams empty = Ui.lp(0, 1, 1);
            empty.leftMargin = Ui.dp(a, 6);
            row.addView(new View(a), empty);
        }
        if (gpus.isEmpty()) {
            card.addView(Ui.small(a, a.getString(R.string.gpu_no_gpus)),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        return card;
    }

    private View meter(String label, double percent, double owned, String summary) {
        LinearLayout row = Ui.row(a);
        row.addView(Ui.label(a, label, 10, Ui.muted(a), true), Ui.lp(Ui.dp(a, 34), Ui.WRAP));
        double total = Double.isFinite(percent) ? percent : 0;
        row.addView(Ui.bar(a, total, owned, bandColor(total)), Ui.lp(0, Ui.dp(a, 8), 1));
        if (summary != null)
            row.addView(
                    Ui.label(a, summary, 10, Ui.muted(a), true),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
        return row;
    }

    private View gpuTile(JSONObject gpu, JSONArray processes, JSONArray serverJobs, boolean pmon) {
        int index = gpu.optInt("index");
        GpuOwnership own = GpuOwnership.compute(gpu, processes, serverJobs, pmon);
        double used = gpu.optDouble("memory_used_mb", 0);
        double total = gpu.optDouble("memory_total_mb", 0);
        LinearLayout tile = Ui.column(a);
        int inset = Ui.dp(a, 6);
        tile.setPadding(inset, inset, inset, inset);
        boolean active = !own.jobIds.isEmpty();
        tile.setBackground(
                Ui.rounded(
                        active ? Ui.accentSoft(a) : Ui.cardColor(a),
                        active ? Ui.accent(a) : Ui.border(a),
                        a,
                        7));
        LinearLayout title = Ui.row(a);
        title.addView(Ui.label(a, "GPU " + index, 11, Ui.text(a), true));
        String summary =
                Fmt.pct(own.totalUtilPct)
                        + " · "
                        + (total > 0
                                ? String.format(
                                        java.util.Locale.getDefault(),
                                        "%.1f/%.0fG",
                                        used / 1024,
                                        total / 1024)
                                : "—");
        TextView value = Ui.oneLine(Ui.label(a, summary, 10, Ui.muted(a), false));
        value.setGravity(android.view.Gravity.END);
        title.addView(value, Ui.lp(0, Ui.WRAP, 1));
        tile.addView(title);
        tile.addView(
                meter(own.utilEstimated ? "UTIL~" : "UTIL", own.totalUtilPct, own.utilPct, null));
        tile.addView(meter("MEM", own.totalMemPct, own.memPct, null));
        if (active) {
            for (JSONObject job : SessionThread.objects(serverJobs)) {
                if (!own.jobIds.contains(job.optString("id"))) continue;
                String label = value(job, "task");
                if (label.isEmpty()) label = value(job, "job");
                if (label.isEmpty()) label = value(job, "id");
                tile.addView(Ui.oneLine(Ui.label(a, label, 10, Ui.accent(a), false)));
                break;
            }
        }
        String details =
                value(gpu, "name")
                        + "\n"
                        + a.getString(R.string.gpu_util, Fmt.pct(own.totalUtilPct))
                        + " · "
                        + a.getString(
                                own.utilEstimated ? R.string.gpu_owned_est : R.string.gpu_owned,
                                Fmt.pct(own.utilPct))
                        + "\n"
                        + a.getString(R.string.gpu_mem, Fmt.mb(used), Fmt.mb(total))
                        + " · "
                        + a.getString(R.string.gpu_owned, Fmt.mb(own.memMb))
                        + (own.unknownMemory > 0 ? " (+" + own.unknownMemory + " ?)" : "");
        tile.setContentDescription(
                "GPU " + index + ". " + details + ". " + a.getString(R.string.gpu_processes));
        Ui.clickable(tile, v -> processes(index, processes, details));
        return tile;
    }

    private void processes(int index, JSONArray procs, String summary) {
        StringBuilder details = new StringBuilder();
        for (JSONObject proc : SessionThread.objects(procs)) {
            if (proc.optInt("gpu_index", -1) != index) continue;
            if (details.length() > 0) details.append("\n\n");
            details.append("PID ").append(proc.optString("pid", "—"));
            for (String key : new String[] {"user", "name", "job_id"})
                if (!proc.isNull(key) && !proc.optString(key).isEmpty())
                    details.append(" · ").append(proc.optString(key));
            if (!proc.isNull("memory_mb"))
                details.append("\n").append(Fmt.mb(proc.optDouble("memory_mb")));
            if (!proc.isNull("sm_pct"))
                details.append(" · ").append(Fmt.pct(proc.optDouble("sm_pct")));
        }
        new SessionDialogs(a)
                .message(
                        a.getString(R.string.gpu_processes) + " · GPU " + index,
                        summary
                                + "\n\n"
                                + (details.length() == 0
                                        ? a.getString(R.string.gpu_no_processes)
                                        : details.toString()));
    }

    private int bandColor(double pct) {
        switch (GpuOwnership.band(pct)) {
            case "ok":
                return Ui.ok(a);
            case "warn":
                return Ui.warn(a);
            default:
                return Ui.danger(a);
        }
    }

    private View jobRow(JSONObject job) {
        LinearLayout card = Ui.card(a);
        String status = job.optString("status");
        LinearLayout row = Ui.row(a);
        row.addView(
                Ui.chip(
                        a,
                        Labels.of(a, status),
                        Ui.statusColor(a, status),
                        Ui.statusSoft(a, status)));
        String id = value(job, "id");
        String name = value(job, "job");
        String label = name.isEmpty() ? id : name;
        row.addView(Ui.label(a, label, 14, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        card.addView(row);

        ArrayList<String> meta = new ArrayList<>();
        String server = value(job, "server");
        if (!server.isEmpty()) meta.add(server);
        JSONArray indices = job.optJSONArray("gpu_indices");
        if (indices != null && indices.length() > 0) {
            ArrayList<String> gpus = new ArrayList<>();
            for (int i = 0; i < indices.length(); i++) gpus.add(indices.optString(i));
            meta.add("GPU " + TextUtils.join(", ", gpus));
        }
        String owner = value(job, "owner");
        if (!owner.isEmpty()) meta.add(owner);
        String task = value(job, "task");
        if (!task.isEmpty()) meta.add(task);
        if (!meta.isEmpty()) card.addView(Ui.small(a, TextUtils.join(" · ", meta)));

        String session = value(job, "session");
        if (!session.isEmpty()) {
            Ui.clickable(card, v -> a.startActivity(RunActivity.intent(a, session, label)));
        }
        if (id.isEmpty()) return card;
        Button toggle = Ui.button(a, "", false, false);
        card.addView(toggle, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        LinearLayout details = Ui.column(a);
        card.addView(details);
        bindJobDetails(job, toggle, details);
        toggle.setOnClickListener(
                v -> {
                    if (!expandedJobs.remove(id)) expandedJobs.add(id);
                    bindJobDetails(job, toggle, details);
                });
        return card;
    }

    private void bindJobDetails(JSONObject job, Button toggle, LinearLayout details) {
        String id = value(job, "id");
        boolean expanded = expandedJobs.contains(id);
        toggle.setText(expanded ? R.string.review_collapse : R.string.gpu_job_details);
        details.removeAllViews();
        details.setVisibility(expanded ? View.VISIBLE : View.GONE);
        if (!expanded) return;
        details.addView(Ui.small(a, id));
        for (String key :
                new String[] {
                    "created_at",
                    "started_at",
                    "ended_at",
                    "pid",
                    "cwd",
                    "command",
                    "gpu_count",
                    "timeout_minutes",
                    "min_free_memory_mb",
                    "max_utilization_pct"
                }) {
            String value = value(job, key);
            if (!value.isEmpty()) {
                TextView fact = Ui.small(a, key + " · " + value);
                fact.setTextIsSelectable(true);
                details.addView(fact);
            }
        }
        if (!job.isNull("exit_code")) {
            details.addView(
                    Ui.small(a, a.getString(R.string.gpu_exit_code, job.optString("exit_code"))));
        }
        String error = value(job, "error");
        if (!error.isEmpty()) details.addView(Ui.label(a, error, 14, Ui.danger(a), false));
        details.addView(Ui.heading(a, a.getString(R.string.gpu_recent_output)));
        String tail = value(job, "log_tail");
        TextView output = Ui.small(a, tail.isEmpty() ? a.getString(R.string.gpu_no_output) : tail);
        if (!tail.isEmpty()) {
            output.setTypeface(Typeface.MONOSPACE);
            output.setTextIsSelectable(true);
        }
        details.addView(output);
        String log = GpuDashboardModel.output(job);
        if (!log.isEmpty()) {
            Button logs = Ui.button(a, a.getString(R.string.gpu_view_log), false, false);
            logs.setOnClickListener(v -> new SessionDialogs(a).message(id, log));
            details.addView(logs);
        }
        String task = value(job, "task");
        if (task.matches("(?:[A-Z]{1,6}-)?[0-9]+")) {
            Button open = Ui.button(a, a.getString(R.string.gpu_open_task, task), false, false);
            open.setOnClickListener(
                    v ->
                            a.startActivity(
                                    task.startsWith("T-")
                                            ? TaskActivity.intent(a, task)
                                            : NodeActivity.intent(a, task)));
            details.addView(open, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        String session = value(job, "session");
        if (!session.isEmpty()) {
            Button open = Ui.button(a, a.getString(R.string.gpu_open_session), false, false);
            open.setOnClickListener(
                    v -> a.startActivity(RunActivity.intent(a, session, value(job, "job"))));
            details.addView(open, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
    }

    private static String value(JSONObject job, String key) {
        return job.isNull(key) ? "" : job.optString(key);
    }
}
