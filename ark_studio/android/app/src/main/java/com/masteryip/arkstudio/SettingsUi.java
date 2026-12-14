/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.Locale;
import java.util.function.Consumer;

/** Shared visual building blocks for native Settings sections. */
final class SettingsUi {
    private SettingsUi() {}

    static LinearLayout sectionCard(WorkspaceSettingsActivity a, String title, String lead) {
        return sectionCard(a, a.content, title, lead, null, 0, 0);
    }

    static LinearLayout sectionCard(
            WorkspaceSettingsActivity a,
            String title,
            String lead,
            String pillText,
            int pillColor,
            int pillFill) {
        return sectionCard(a, a.content, title, lead, pillText, pillColor, pillFill);
    }

    static LinearLayout sectionCard(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String title,
            String lead,
            String pillText,
            int pillColor,
            int pillFill) {
        LinearLayout card = Ui.card(a);
        LinearLayout head = Ui.row(a);
        head.addView(Ui.label(a, title, 15, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        if (pillText != null && !pillText.isEmpty()) {
            head.addView(Ui.chip(a, pillText, pillColor, pillFill));
        }
        card.addView(head);
        if (lead != null && !lead.isEmpty()) {
            TextView sub = Ui.small(a, lead);
            sub.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 6));
            card.addView(sub);
        }
        parent.addView(card);
        return card;
    }

    static void factRow(WorkspaceSettingsActivity a, LinearLayout parent, String key, String value) {
        if (value == null || value.isEmpty()) return;
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 4));
        row.addView(Ui.small(a, key), Ui.lp(0, Ui.WRAP, 1));
        TextView v = Ui.label(a, value, 13, Ui.text(a), false);
        v.setGravity(Gravity.END);
        v.setTextIsSelectable(true);
        row.addView(v, Ui.lp(0, Ui.WRAP, 1.3f));
        parent.addView(row);
    }

    static CheckBox checkRow(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String label,
            String hint,
            boolean checked,
            boolean enabled,
            Consumer<Boolean> onToggle) {
        CheckBox box = new CheckBox(a);
        box.setText(label);
        box.setTextColor(Ui.text(a));
        box.setTextSize(14);
        box.setMinHeight(Ui.dp(a, 44));
        box.setChecked(checked);
        box.setEnabled(enabled);
        parent.addView(box);
        if (hint != null && !hint.isEmpty()) {
            TextView sub = Ui.small(a, hint);
            sub.setPadding(Ui.dp(a, 32), 0, 0, Ui.dp(a, 6));
            parent.addView(sub);
        }
        if (onToggle != null) {
            box.setOnClickListener(new CheckClick(box, onToggle));
        }
        return box;
    }

    static LinearLayout selectRow(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String label,
            String value,
            boolean enabled,
            Runnable onClick) {
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 8));
        row.setMinimumHeight(Ui.dp(a, 44));
        LinearLayout copy = Ui.column(a);
        copy.addView(Ui.label(a, label, 14, Ui.text(a), false));
        if (value != null && !value.isEmpty()) {
            copy.addView(Ui.small(a, value));
        }
        row.addView(copy, Ui.lp(0, Ui.WRAP, 1));
        if (enabled && onClick != null) {
            row.addView(Ui.label(a, "›", 19, Ui.muted(a), false));
            Ui.clickable(row, click(onClick));
        }
        parent.addView(row);
        return row;
    }

    static void infoNote(WorkspaceSettingsActivity a, LinearLayout parent, String text) {
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        TextView tv = Ui.small(a, text);
        tv.setTextIsSelectable(true);
        box.addView(tv);
        parent.addView(box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
    }

    static void desktopScopeNote(WorkspaceSettingsActivity a, LinearLayout parent, String detail) {
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.warnSoft(a), Ui.border(a), a, 8));
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        box.addView(Ui.label(a, a.getString(R.string.setp_desktop_only_title), 12, Ui.warn(a), true));
        TextView tv = Ui.small(a, detail);
        tv.setPadding(0, Ui.dp(a, 2), 0, 0);
        box.addView(tv);
        parent.addView(box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
    }

    static boolean isMobileScopeError(ApiException err) {
        if (err == null || err.getStatus() != 403) return false;
        String code = err.getCode();
        return "MOBILE_SCOPE".equals(code)
                || (code != null && code.startsWith("MOBILE_") && code.endsWith("_BLOCKED"));
    }

    static Button actionButton(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String label,
            boolean primary,
            boolean danger,
            Runnable onClick) {
        Button btn = Ui.button(a, label, primary, danger);
        btn.setOnClickListener(click(onClick));
        parent.addView(btn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 4, 6, 4));
        return btn;
    }

    static void copyToClipboard(WorkspaceSettingsActivity a, String label, String text) {
        ClipboardManager cm = (ClipboardManager) a.getSystemService(Context.CLIPBOARD_SERVICE);
        if (cm != null) {
            cm.setPrimaryClip(ClipData.newPlainText(label, text));
            a.toast(a.getString(R.string.setp_copied));
        }
    }

    static void openExternalUrl(WorkspaceSettingsActivity a, String url) {
        if (url == null || url.isEmpty()) return;
        try {
            a.startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
        } catch (Exception ignored) {
            copyToClipboard(a, "URL", url);
        }
    }

    static String formatBytes(long bytes) {
        if (bytes < 1024L) return bytes + " B";
        if (bytes < 1024L * 1024L) return String.format(Locale.ROOT, "%.1f KB", bytes / 1024.0);
        if (bytes < 1024L * 1024L * 1024L)
            return String.format(Locale.ROOT, "%.1f MB", bytes / (1024.0 * 1024.0));
        return String.format(Locale.ROOT, "%.2f GB", bytes / (1024.0 * 1024.0 * 1024.0));
    }

    static View colorSwatch(WorkspaceSettingsActivity a, String hex) {
        View v = new View(a);
        int fill = Ui.accent(a);
        try {
            if (hex != null && hex.matches("^#[0-9a-fA-F]{6}$")) {
                fill = android.graphics.Color.parseColor(hex);
            }
        } catch (IllegalArgumentException ignored) {
            // fallback accent
        }
        v.setBackground(Ui.rounded(fill, Ui.border(a), a, 6));
        return v;
    }

    // ------------------------------------------------------------- Shared zero-lambda action & API helpers

    private static final class CheckClick implements View.OnClickListener {
        private final CheckBox box;
        private final Consumer<Boolean> cb;
        CheckClick(CheckBox box, Consumer<Boolean> cb) { this.box = box; this.cb = cb; }
        @Override public void onClick(View v) { cb.accept(box.isChecked()); }
    }

    static View.OnClickListener click(Runnable r) {
        return Async.click(r);
    }

    private static final class UiAction implements Runnable {
        final int op;
        final WorkspaceSettingsActivity a;
        final int titleRes;
        final String s1;
        final String s2;
        final Intent intent;
        final ApiOp apiOp;

        UiAction(int op, WorkspaceSettingsActivity a, int titleRes, String s1, String s2, Intent intent, ApiOp apiOp) {
            this.op = op;
            this.a = a;
            this.titleRes = titleRes;
            this.s1 = s1;
            this.s2 = s2;
            this.intent = intent;
            this.apiOp = apiOp;
        }

        @Override
        public void run() {
            switch (op) {
                case 0: a.openSetting(s1); break;
                case 1: a.show(s1); break;
                case 2: openExternalUrl(a, s1); break;
                case 3: copyToClipboard(a, s1, s2); break;
                case 4: a.startActivity(intent); break;
                case 5: a.dialogs.message(s1, s2); break;
                case 6: a.openWeb(s1); break;
                case 7: new SettingsPersonalSections(a).confirmSignOut(); break;
                case 8: a.call(apiOp, apiOp); break;
                case 9: a.dialogs.confirm(titleRes, s2, new UiAction(8, a, 0, null, null, null, apiOp)); break;
                default: break;
            }
        }
    }

    static Runnable openTab(WorkspaceSettingsActivity a, String page) {
        return new UiAction(0, a, 0, page, null, null, null);
    }

    static Runnable showTab(WorkspaceSettingsActivity a, String page) {
        return new UiAction(1, a, 0, page, null, null, null);
    }

    static Runnable openUrlRun(WorkspaceSettingsActivity a, String url) {
        return new UiAction(2, a, 0, url, null, null, null);
    }

    static Runnable copyRun(WorkspaceSettingsActivity a, String label, String text) {
        return new UiAction(3, a, 0, label, text, null, null);
    }

    static Runnable startActivityRun(WorkspaceSettingsActivity a, Intent intent) {
        return new UiAction(4, a, 0, null, null, intent, null);
    }

    static Runnable messageRun(WorkspaceSettingsActivity a, String title, String body) {
        return new UiAction(5, a, 0, title, body, null, null);
    }

    static Runnable openWebRun(WorkspaceSettingsActivity a, String hash) {
        return new UiAction(6, a, 0, hash, null, null, null);
    }

    static Runnable signOutRun(WorkspaceSettingsActivity a) {
        return new UiAction(7, a, 0, null, null, null, null);
    }

    private static final class ApiOp implements Async.Work<JSONObject>, Async.Done<JSONObject> {
        final WorkspaceSettingsActivity a;
        final String verb;
        final String path;
        final JSONObject body;
        final int toastRes;
        final boolean reload;
        final Async.Done<JSONObject> customDone;

        ApiOp(WorkspaceSettingsActivity a, String verb, String path, JSONObject body,
              int toastRes, boolean reload, Async.Done<JSONObject> customDone) {
            this.a = a;
            this.verb = verb;
            this.path = path;
            this.body = body;
            this.toastRes = toastRes;
            this.reload = reload;
            this.customDone = customDone;
        }

        @Override
        public JSONObject run() throws Exception {
            JSONObject payload = body != null ? body : new JSONObject();
            if ("DELETE".equals(verb)) return a.api.delete(path);
            if ("PATCH".equals(verb)) return a.api.patch(path, payload);
            if ("GET".equals(verb)) return a.api.get(path);
            return a.api.post(path, payload);
        }

        @Override
        public void ok(JSONObject data) {
            if (customDone != null) {
                customDone.ok(data);
                return;
            }
            if (toastRes != 0) a.toast(a.getString(toastRes));
            if (reload) a.reload();
        }
    }

    static Async.Done<JSONObject> reloadDone(WorkspaceSettingsActivity a) {
        return new ApiOp(a, null, null, null, 0, true, null);
    }

    static void callApi(
            WorkspaceSettingsActivity a, String verb, String path, JSONObject body,
            int toastRes, boolean reload) {
        ApiOp op = new ApiOp(a, verb, path, body, toastRes, reload, null);
        a.call(op, op);
    }

    static void callApi(
            WorkspaceSettingsActivity a, String verb, String path, JSONObject body,
            Async.Done<JSONObject> done) {
        ApiOp op = new ApiOp(a, verb, path, body, 0, false, done);
        a.call(op, op);
    }

    static Runnable apiRun(
            WorkspaceSettingsActivity a, String verb, String path, JSONObject body,
            int toastRes, boolean reload) {
        return new UiAction(8, a, 0, null, null, null, new ApiOp(a, verb, path, body, toastRes, reload, null));
    }

    static JSONObject obj(Object... kv) {
        JSONObject o = new JSONObject();
        for (int i = 0; i + 1 < kv.length; i += 2) {
            try {
                o.put(String.valueOf(kv[i]), kv[i + 1]);
            } catch (Exception ignored) {
            }
        }
        return o;
    }

    private static final class PutField<T> implements Consumer<T>, java.util.function.DoubleConsumer {
        private final JSONObject target;
        private final String key;
        PutField(JSONObject target, String key) { this.target = target; this.key = key; }
        @Override public void accept(T val) {
            try { target.put(key, val); } catch (Exception ignored) {}
        }
        @Override public void accept(double val) {
            try { target.put(key, val); } catch (Exception ignored) {}
        }
    }

    static <T> Consumer<T> putField(JSONObject target, String key) {
        return new PutField<>(target, key);
    }

    static java.util.function.DoubleConsumer putDouble(JSONObject target, String key) {
        return new PutField<>(target, key);
    }

    static Runnable confirmApi(
            WorkspaceSettingsActivity a, int titleRes, String msg,
            String verb, String path, JSONObject body, boolean reload) {
        return new UiAction(9, a, titleRes, null, msg, null, new ApiOp(a, verb, path, body, 0, reload, null));
    }

    private static final class TabLoader implements Consumer<JSONObject> {
        final WorkspaceSettingsActivity a;
        final String tab;
        TabLoader(WorkspaceSettingsActivity a, String tab) { this.a = a; this.tab = tab; }

        @Override
        public void accept(JSONObject data) {
            switch (tab) {
                case "projects":
                    new SettingsPersonalSections(a).renderProjects(data.optJSONArray("projects"), false);
                    break;
                case "project":
                    a.project(data);
                    break;
                case "markers":
                    new SettingsProjectSections(a).renderMarkersCard(data.optJSONObject("settings"));
                    break;
                case "schedules":
                    new ScheduleSettings(a, data).render(data);
                    break;
                case "projectAgents":
                    new SettingsAgentSections(a).renderProjectAgentsCard(data.optJSONObject("settings"));
                    break;
                case "projectAssistant":
                    new SettingsAgentSections(a).renderProjectAssistantCard(data.optJSONObject("settings"));
                    break;
                case "projectModelAccounts":
                    new SettingsAgentSections(a).renderModelAccountsCard(data);
                    break;
                case "skills":
                    new SettingsAgentSections(a).renderSkillsCard(data);
                    break;
                case "worktrees":
                    new SettingsAgentSections(a).renderWorktreesCard(data);
                    break;
                case "archiveProject":
                case "deleteProject":
                    a.projectLifecycle(data);
                    break;
                case "trash":
                    new SettingsProjectSections(a).renderTrash(data.optJSONArray("units"));
                    break;
                case "othersReviews":
                    a.othersReviewsOnly(data.optJSONObject("profile"));
                    break;
                case "homeFilter":
                    new SettingsAppearanceSection(a).renderHomeFilterOnly(data.optJSONObject("profile"));
                    break;
                case "experimental":
                    new SettingsPersonalSections(a).renderExperimentalOnly(data.optJSONObject("profile"));
                    break;
                default:
                    break;
            }
        }
    }

    static boolean dispatchLoadedTab(WorkspaceSettingsActivity a, String tab) {
        String path;
        switch (tab) {
            case "projects": path = "/api/projects"; break;
            case "project": path = "/api/project"; break;
            case "markers":
            case "projectAgents":
            case "projectAssistant": path = "/api/project/settings"; break;
            case "schedules": path = "/api/project/schedules"; break;
            case "projectModelAccounts": path = "/api/project/model-accounts"; break;
            case "skills": path = "/api/skills"; break;
            case "worktrees": path = "/api/worktrees"; break;
            case "archiveProject":
            case "deleteProject": path = "/api/bootstrap"; break;
            case "trash": path = "/api/trash"; break;
            case "othersReviews":
            case "homeFilter":
            case "experimental": path = "/api/me"; break;
            default: return false;
        }
        a.load(path, new TabLoader(a, tab));
        return true;
    }
}
