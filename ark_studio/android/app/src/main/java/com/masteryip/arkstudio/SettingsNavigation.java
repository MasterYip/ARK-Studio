/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.drawable.Drawable;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.content.ContextCompat;

import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.Locale;

/** The search field and horizontally scrolling scope/category navigation matching settings-tabs.js. */
final class SettingsNavigation {
    static final int[] SCOPES = {
        R.string.prefs_personal,
        R.string.prefs_project,
        R.string.web_settings_scope_admin_label,
        R.string.prefs_device
    };
    private static final int[] ICONS = {
        R.drawable.ic_web_user,
        R.drawable.ic_web_folder,
        R.drawable.ic_web_layers,
        R.drawable.ic_web_smartphone
    };
    static final String[][] PAGES = {
        {
            "profile",
            "personalAgents",
            "display",
            "graphs",
            "notifications",
            "input",
            "projects",
            "tokens",
            "mobile"
        },
        {"project", "lines", "schedules", "agents", "data", "trash", "members", "resources"},
        {"admin", "storage", "health", "providers", "gpu", "remoteAccess"},
        {"app", "browser", "plugins"}
    };

    private final WorkspaceSettingsActivity a;
    final HorizontalScrollView strip;
    final EditText search;
    private final LinearLayout chips;
    private boolean updating;

    SettingsNavigation(WorkspaceSettingsActivity activity) {
        a = activity;
        strip = new HorizontalScrollView(a);
        strip.setHorizontalScrollBarEnabled(false);
        strip.setBackgroundColor(Ui.bg(a));
        LinearLayout row = Ui.row(a);
        row.setPadding(Ui.dp(a, 8), Ui.dp(a, 5), Ui.dp(a, 8), Ui.dp(a, 5));
        strip.addView(row);
        search =
                Ui.input(
                        a,
                        a.getString(R.string.prefs_search),
                        android.text.InputType.TYPE_CLASS_TEXT);
        search.setSingleLine();
        search.setTextSize(13);
        search.setImeOptions(android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH);
        row.addView(search, Ui.margins(a, Ui.dp(a, 119), Ui.dp(a, 38), 0, 0, 4, 0));
        chips = Ui.row(a);
        row.addView(chips);
        search.addTextChangedListener(
                new TextWatcher() {
                    @Override
                    public void afterTextChanged(Editable value) {
                        if (!updating) a.searchSettings(value.toString());
                    }

                    @Override
                    public void beforeTextChanged(CharSequence s, int start, int count, int after) {}

                    @Override
                    public void onTextChanged(CharSequence s, int start, int before, int count) {}
                });
        search.setOnEditorActionListener(
                (v, id, event) -> {
                    if (id != android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH) return false;
                    hideKeyboard();
                    return true;
                });
    }

    void hideKeyboard() {
        InputMethodManager imm =
                (InputMethodManager) a.getSystemService(Context.INPUT_METHOD_SERVICE);
        if (imm != null) imm.hideSoftInputFromWindow(search.getWindowToken(), 0);
        search.clearFocus();
    }

    void render(String current, String query, boolean scrollSelected) {
        if (!search.getText().toString().equals(query)) {
            updating = true;
            search.setText(query);
            search.setSelection(query.length());
            updating = false;
        }
        chips.removeAllViews();
        String highlight = primaryTabForNav(current);
        category(highlight, "common", R.drawable.ic_web_home, scrollSelected);
        for (int i = 0; i < PAGES.length; i++) {
            if (i == 2 && !a.adminAccount) continue;
            if (i == 1 && a.session.projectId.isEmpty()) continue;
            int scope = SCOPES[i];
            String key = a.getResources().getResourceEntryName(scope);
            boolean folded =
                    a.getSharedPreferences("settings_navigation", 0).getBoolean(key, false);
            if (scopeIndexOf(highlight) == i) folded = false;
            String name = a.getString(scope);
            if (i == 1 && !a.session.projectName.isEmpty()) name += " · " + a.session.projectName;
            TextView button = chip(name, ICONS[i], false);
            final boolean isFolded = folded;
            Ui.clickable(
                    button,
                    v -> {
                        a.getSharedPreferences("settings_navigation", 0)
                                .edit()
                                .putBoolean(key, !isFolded)
                                .apply();
                        render(current, query, false);
                    });
            if (!folded) {
                for (String page : PAGES[i]) category(highlight, page, 0, scrollSelected);
            }
        }
        category(highlight, "about", R.drawable.ic_web_overview, scrollSelected);
    }

    private void category(String current, String page, int icon, boolean scrollSelected) {
        TextView item = chip(a.getString(a.title(page)), icon, page.equals(current));
        Ui.clickable(
                item,
                v -> {
                    hideKeyboard();
                    a.openSetting(page);
                });
        if (scrollSelected && page.equals(current)) {
            item.post(
                    () ->
                            strip.scrollTo(
                                    "common".equals(page)
                                            ? 0
                                            : Math.max(
                                                    0,
                                                    chips.getLeft()
                                                            + item.getLeft()
                                                            - Ui.dp(a, 30)),
                                    0));
        }
    }

    private TextView chip(String name, int icon, boolean active) {
        TextView v =
                Ui.oneLine(Ui.label(a, name, 12, active ? Ui.text(a) : Ui.muted(a), true));
        v.setGravity(Gravity.CENTER);
        v.setSelected(active);
        v.setPadding(Ui.dp(a, 9), 0, Ui.dp(a, 9), 0);
        v.setBackground(Ui.rounded(Ui.cardColor(a), active ? Ui.accent(a) : Ui.border(a), a, 8));
        if (icon != 0) {
            Drawable d = ContextCompat.getDrawable(a, icon);
            if (d != null) {
                d = d.mutate();
                d.setTint(active ? Ui.accent(a) : Ui.muted(a));
                d.setBounds(0, 0, Ui.dp(a, 13), Ui.dp(a, 13));
                v.setCompoundDrawablesRelative(d, null, null, null);
                v.setCompoundDrawablePadding(Ui.dp(a, 5));
            }
        }
        chips.addView(v, Ui.margins(a, Ui.WRAP, Ui.dp(a, 40), 0, 0, 4, 0));
        return v;
    }

    static String primaryTabForNav(String page) {
        if (page == null) return "common";
        switch (page) {
            case "sessionDefaults":
            case "assistant":
            case "autoApproval":
            case "personalAgentRules":
                return "personalAgents";
            case "homeFilter":
                return "display";
            case "othersReviews":
                return "notifications";
            case "guidance":
            case "experimental":
                return "input";
            case "markers":
                return "lines";
            case "projectAgents":
            case "projectAssistant":
            case "projectAutoApprovalPolicy":
            case "projectModelAccounts":
            case "skills":
            case "worktrees":
                return "agents";
            case "archiveProject":
            case "deleteProject":
                return "data";
            case "serverTerminal":
                return "health";
            case "tunnel":
                return "remoteAccess";
            case "localWorker":
            case "notifyPermission":
                return "browser";
            default:
                return page;
        }
    }

    static int scopeIndexOf(String page) {
        String primary = primaryTabForNav(page);
        for (int i = 0; i < PAGES.length; i++) {
            for (String entry : PAGES[i]) {
                if (entry.equals(primary)) return i;
            }
        }
        return -1;
    }

    int scopeOf(String page) {
        int idx = scopeIndexOf(page);
        return idx >= 0 ? SCOPES[idx] : R.string.web_settings;
    }

    void results(String query) {
        String find = query.trim().toLowerCase(Locale.ROOT);
        boolean any = false;
        ArrayList<String> candidates = new ArrayList<>();
        for (int i = 0; i < PAGES.length; i++) {
            if (i == 2 && !a.adminAccount) continue;
            if (i == 1 && a.session.projectId.isEmpty()) continue;
            for (String page : PAGES[i]) candidates.add(page);
        }
        candidates.add("about");

        for (String page : candidates) {
            String label = a.getString(a.title(page));
            ArrayList<String> matches = new ArrayList<>();
            for (String entry : a.searchEntries(page)) {
                if (entry.toLowerCase(Locale.ROOT).contains(find)) matches.add(entry);
            }
            String hint = a.hint(page);
            String scopeLabel = a.getString(scopeOf(page));
            if (matches.isEmpty()
                    && !label.toLowerCase(Locale.ROOT).contains(find)
                    && !hint.toLowerCase(Locale.ROOT).contains(find)
                    && !scopeLabel.toLowerCase(Locale.ROOT).contains(find)) continue;
            any = true;
            a.settingsHeading(page);
            if ("notifications".equals(page)) {
                a.notificationControls(a.content);
                continue;
            }
            String details =
                    matches.isEmpty() ? hint : android.text.TextUtils.join(" · ", matches);
            a.settingsLink(
                    a.content,
                    0,
                    label,
                    details,
                    () -> {
                        hideKeyboard();
                        a.openSetting(page);
                    });
        }
        if (!any) a.content.addView(Ui.small(a, a.getString(R.string.prefs_no_match)));
    }
}
