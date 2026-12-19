/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.content.res.Configuration;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDelegate;
import androidx.core.os.LocaleListCompat;

import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Ui;

final class WorkspaceMenu {
    private WorkspaceMenu() {}

    static void show(BaseActivity a) {
        LinearLayout body = Ui.column(a);
        body.setPadding(0, 0, 0, Ui.dp(a, 6));
        ScrollView scroll = new ScrollView(a);
        scroll.addView(body);
        WorkspaceSheet d = new WorkspaceSheet(a, R.string.workspace_menu_heading);
        d.body.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));
        int[] labels = {
            R.string.nav_home,
            R.string.shell_research,
            R.string.shell_map,
            R.string.shell_execute,
            R.string.web_assistant,
            R.string.web_settings,
            R.string.web_editor,
            R.string.shell_topics,
            R.string.oe_assets,
            R.string.distribution
        };
        String[] routes = {
            WebRoutes.HOME,
            WebRoutes.IDEAS,
            WebRoutes.MAP,
            WebRoutes.RUNS,
            WebRoutes.ASSISTANT,
            WebRoutes.SETTINGS,
            WebRoutes.EDITOR,
            "#/research/topics",
            WebRoutes.OUTPUT,
            "#/distribution"
        };
        int[] icons = {
            R.drawable.ic_web_home,
            R.drawable.ic_web_bulb,
            R.drawable.ic_web_map,
            R.drawable.ic_web_play,
            R.drawable.ic_web_message,
            R.drawable.ic_web_settings,
            R.drawable.ic_web_edit,
            R.drawable.ic_web_route,
            R.drawable.ic_web_palette,
            R.drawable.ic_web_send
        };
        for (int i = 0; i < labels.length; i += 3) {
            LinearLayout row = Ui.row(a);
            body.addView(row);
            for (int j = i; j < Math.min(i + 3, labels.length); j++) {
                final String route = routes[j];
                boolean active =
                        route.equals(a.workspaceWebRoute())
                                || (route.equals(WebRoutes.IDEAS) && a instanceof ResearchActivity)
                                || (route.equals(WebRoutes.RUNS)
                                        && a.workspaceWebRoute().startsWith("#/execute/"));
                LinearLayout tile = Ui.column(a);
                tile.setGravity(android.view.Gravity.CENTER);
                tile.setMinimumHeight(Ui.dp(a, 62));
                tile.setBackground(
                        Ui.rounded(
                                active ? Ui.accentSoft(a) : Ui.color(a, R.color.ark_secondary_bg),
                                active ? Ui.accent(a) : Ui.border(a),
                                a,
                                10));
                android.widget.ImageView icon = new android.widget.ImageView(a);
                icon.setImageResource(icons[j]);
                icon.setColorFilter(Ui.color(a, R.color.ark_link));
                tile.addView(icon, Ui.lp(Ui.dp(a, 19), Ui.dp(a, 19)));
                TextView caption =
                        Ui.label(
                                a,
                                a.getString(labels[j]),
                                10.5f,
                                active ? Ui.text(a) : Ui.muted(a),
                                false);
                caption.setGravity(android.view.Gravity.CENTER);
                tile.addView(caption, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 5, 0, 0));
                tile.setContentDescription(a.getString(labels[j]));
                tile.setSelected(active);
                Ui.clickable(
                        tile,
                        v -> {
                            d.dismiss();
                            open(a, route);
                        });
                LinearLayout.LayoutParams cell = Ui.lp(0, Ui.WRAP, 1);
                int margin = Ui.dp(a, 3);
                cell.setMargins(margin, margin, margin, margin);
                row.addView(tile, cell);
            }
            for (int j = labels.length - i; j < 3; j++)
                row.addView(new android.view.View(a), Ui.lp(0, 1, 1));
        }

        LinearLayout primary = Ui.row(a);
        body.addView(primary, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));
        action(a, primary, R.drawable.ic_web_search, a.getString(R.string.workspace_menu_search), d, () -> new CommandPalette(a).show());
        if (!a.session.isReadOnly())
            action(
                    a,
                    primary,
                    R.drawable.ic_web_plus, a.getString(R.string.workspace_menu_create),
                    d,
                    () -> WorkspaceForms.create(a, "", Links.reloadRun(a)));
        action(a, primary, R.drawable.ic_web_folder, a.getString(R.string.picker_project), d, () -> {
            if (a instanceof ShellActivity) ((ShellActivity)a).manageProjects();
            else a.openProjects(true);
        });
        LinearLayout other = Ui.row(a);
        body.addView(other);
        action(a, other, R.drawable.ic_web_inbox, a.getString(R.string.status_inbox), d, a::showInbox);
        action(
                a,
                other,
                (a.getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES
                        ? R.drawable.ic_web_sun : R.drawable.ic_web_moon, a.getString(R.string.menu_theme_short),
                d,
                () -> toggleTheme(a));
        action(
                a,
                other,
                R.drawable.ic_web_globe, a.getString(R.string.menu_language),
                d,
                () -> toggleLanguage(a));
        action(a, other, R.drawable.ic_web_download, a.getString(R.string.menu_export_short), d, () -> open(a, "#/export"));
        if (!a.session.isReadOnly()) {
            LinearLayout transfer = Ui.row(a);
            body.addView(transfer);
            action(a, transfer, R.drawable.ic_web_plus, a.getString(R.string.wi_import), d, () -> WorkspaceImport.show(a));
        }
        if (a.workspaceWebRoute().startsWith("#/execute/")) {
            LinearLayout files = Ui.row(a);
            body.addView(files);
            action(
                    a,
                    files,
                    R.drawable.ic_web_folder, a.getString(R.string.web_files),
                    d,
                    com.masteryip.arkstudio.ui.Async.start(a, WorkspaceFilesActivity.intent(a)));
            action(a, files, R.drawable.ic_nav_tasks, a.getString(R.string.nav_tasks), d, () -> open(a, WebRoutes.BOARD));
        }
        d.show();
    }

    static void toggleTheme(BaseActivity a) {
        boolean dark =
                (a.getResources().getConfiguration().uiMode
                                & Configuration.UI_MODE_NIGHT_MASK)
                        == Configuration.UI_MODE_NIGHT_YES;
        int mode =
                dark
                        ? AppCompatDelegate.MODE_NIGHT_NO
                        : AppCompatDelegate.MODE_NIGHT_YES;
        a.getSharedPreferences("appearance", 0).edit().putInt("night", mode).apply();
        AppCompatDelegate.setDefaultNightMode(mode);
    }

    static void toggleLanguage(BaseActivity a) {
        AppLanguage.showPicker(a, mode -> AppLanguage.setMode(a, mode));
    }

    private static void action(
            BaseActivity a, LinearLayout row, int iconId, String title, WorkspaceSheet d, Runnable run) {
        LinearLayout button = Ui.row(a);
        button.setContentDescription(title);
        android.widget.ImageView icon = new android.widget.ImageView(a);
        icon.setImageResource(iconId);
        icon.setColorFilter(Ui.muted(a));
        button.addView(icon, Ui.lp(Ui.dp(a,13), Ui.dp(a,13)));
        TextView label = Ui.label(a, title, 12, Ui.muted(a), true);
        label.setGravity(android.view.Gravity.CENTER);
        button.addView(label, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        int inset = Ui.dp(a, 5);
        button.setPadding(inset, inset, inset, inset);
        button.setGravity(android.view.Gravity.CENTER);
        button.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 9));
        button.setMinimumHeight(Ui.dp(a, 42));
        Ui.clickable(
                button,
                v -> {
                    d.dismiss();
                    run.run();
                });
        LinearLayout.LayoutParams layout =
                row.getOrientation() == LinearLayout.HORIZONTAL
                        ? Ui.lp(0, Ui.WRAP, 1)
                        : Ui.lp(Ui.MATCH, Ui.WRAP);
        int gap = Ui.dp(a, 3);
        layout.setMargins(gap, gap, gap, gap);
        row.addView(button, layout);
    }

    static boolean follow(BaseActivity a, String route) {
        return follow(a, route, a.session.projectId);
    }

    static boolean follow(BaseActivity a, String route, String project) {
        Intent intent = destination(a, route);
        if (intent == null) return false;
        a.openProjectDestination(project, project, intent);
        return true;
    }

    static void open(BaseActivity a, String route) {
        Intent target = destination(a, route);
        if (target == null) return;
        if ((target.getFlags() & (Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_REORDER_TO_FRONT)) != 0) a.leaveWorkspace(com.masteryip.arkstudio.ui.Async.start(a, target));
        else a.startActivity(target);
    }

    private static final class OpenRoute implements Runnable, android.view.View.OnClickListener {
        private final BaseActivity a;
        private final String route;
        OpenRoute(BaseActivity a, String route) { this.a = a; this.route = route; }
        @Override public void run() { open(a, route); }
        @Override public void onClick(android.view.View v) { open(a, route); }
    }

    static Runnable openRun(BaseActivity a, String route) { return new OpenRoute(a, route); }
    static android.view.View.OnClickListener openClick(BaseActivity a, String route) { return new OpenRoute(a, route); }

    private static Intent destination(BaseActivity a, String route) {
        String path = route == null ? "" : route.split("[?]", 2)[0];
        if (path.startsWith("#/join/"))
            return InviteActivity.intent(a, android.net.Uri.decode(path.substring(7)));
        if (path.startsWith("#/editor/")) {
            String key = android.net.Uri.decode(path.substring("#/editor/".length()));
            if (key.startsWith("unit:")) return EditorActivity.unit(a, key.substring(5));
            return EditorActivity.intent(
                    a,
                    "#/editor?path="
                            + android.net.Uri.encode(key.replaceFirst("^(?:ws|file):", "")));
        }
        if (path.equals("#/research/graph")) return WorkspaceMapActivity.open(a);
        if (path.startsWith("#/plan/") || path.startsWith("#/research/"))
            return ResearchActivity.intent(a, route);
        if (path.startsWith("#/settings")) return WorkspaceSettingsActivity.intent(a, route);
        if (path.startsWith("#/execute/sessions/") || path.startsWith("#/session/")) {
            String id = android.net.Uri.decode(path.substring(path.lastIndexOf('/') + 1));
            return RunActivity.intent(a, id, id);
        }
        switch (path) {
            case "#/":
            case "#/overview":
            case WebRoutes.HOME:
                return ShellActivity.workspaceTab(a, ShellActivity.TAB_HOME);
            case "#/tasks":
            case WebRoutes.BOARD:
                return ShellActivity.workspaceTab(a, ShellActivity.TAB_TASKS);
            case WebRoutes.GPU:
                return ShellActivity.workspaceTab(a, ShellActivity.TAB_GPU);
            case "#/execute":
            case "#/execute/runs":
            case WebRoutes.RUNS:
                return ShellActivity.workspaceTab(a, ShellActivity.TAB_RUNS);
            case "#/assistant":
            case "#/chat":
                return new Intent(a, AssistantActivity.class);
            case "#/review":
                return ResearchActivity.intent(a, "#/research/review");
            case "#/plan":
                return ResearchActivity.intent(a, "#/plan/story");
            case "#/ideas":
            case "#/research":
                return ResearchActivity.intent(a, "#/research/ideas");
            case WebRoutes.MAP:
                return WorkspaceMapActivity.open(a);
            case WebRoutes.FILES:
                return WorkspaceFilesActivity.intent(a);
            case WebRoutes.EDITOR:
                return EditorActivity.intent(a, route);
            case "#/production":
            case "#/output":
            case WebRoutes.OUTPUT:
                return OutputActivity.intent(a, WebRoutes.OUTPUT);
            case "#/distribution":
            case "#/output/distribution":
                return OutputActivity.intent(a, "#/distribution");
            case "#/inbox":
                return new Intent(a, InboxActivity.class);
            case "#/myboard":
            case "#/search":
            case "#/export":
            case "#/execute/resources":
                return WorkspaceToolsActivity.intent(a, path);
            default:
                return null;
        }
    }
}
