/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.text.Editable;
import android.text.TextWatcher;
import android.view.KeyEvent;
import android.view.View;
import android.view.ViewGroup;
import android.graphics.Typeface;
import android.widget.TextView;
import android.view.inputmethod.EditorInfo;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ListView;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import org.json.JSONObject;

/** Mobile main-menu search combines navigation and contextual actions with live node matches. */
final class CommandPalette {
    private final BaseActivity owner;
    private final WorkspaceSheet sheet;
    private final EditText query;
    private final ListView list;
    private final List<Entry> commands = new ArrayList<>();
    private final List<Entry> shown = new ArrayList<>();
    private final ArrayAdapter<Entry> adapter;
    private final TextView empty;
    private int active;
    private int generation;
    private Runnable pending;

    private static final class Entry {
        final String title;
        final Runnable choose;
        JSONObject unit;
        Entry(String title, Runnable choose) { this.title=title; this.choose=choose; }
        @Override public String toString() { return title; }
    }

    CommandPalette(BaseActivity owner) {
        this.owner = owner;
        sheet = new WorkspaceSheet(owner,R.string.palette_commands);
        query = Ui.input(owner,owner.getString(R.string.palette_query),android.text.InputType.TYPE_CLASS_TEXT);
        query.setSingleLine(true);query.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        list = new ListView(owner);
        Ui.styleCompactListView(owner, list);
        adapter = new ArrayAdapter<Entry>(owner, 0, shown) {
            @Override public View getView(int position, View existing, ViewGroup parent) {
                Entry entry = getItem(position);
                boolean current = position == active;
                LinearLayout row = Ui.compactPickerRow(
                        owner,
                        entry == null ? "" : entry.toString(),
                        null,
                        null,
                        current ? Ui.accent(owner) : 0,
                        0,
                        0,
                        current,
                        false,
                        true);
                row.setBackground(Ui.rounded(current ? Ui.accentSoft(owner) : 0, 0, owner, 8));
                return row;
            }
        };
        list.setAdapter(adapter);
        empty = Ui.small(owner, owner.getString(R.string.palette_empty));
        sheet.body.addView(query);
        sheet.body.addView(empty);
        sheet.body.addView(list,Ui.lp(Ui.MATCH,Ui.WRAP));
        route(R.string.nav_home,WebRoutes.HOME);
        route(R.string.web_ideas,WebRoutes.IDEAS);
        command(R.string.refresh,Links.refreshRun(owner));
        route(R.string.web_plan,WebRoutes.PLAN);
        route(R.string.web_map,WebRoutes.MAP);
        route(R.string.nav_tasks,WebRoutes.BOARD);
        route(R.string.oe_assets,WebRoutes.OUTPUT);
        route(R.string.distribution,"#/distribution");
        route(R.string.web_assistant,WebRoutes.ASSISTANT);
        route(R.string.web_settings,WebRoutes.SETTINGS);
        route(R.string.prefs_about,"#/settings/about");
        route(R.string.web_editor,WebRoutes.EDITOR);
        route(R.string.web_files,WebRoutes.FILES);
        if (!owner.session.isReadOnly()) command(R.string.workspace_menu_create,
                () -> WorkspaceForms.create(owner,"",Links.reloadRun(owner)));
        route(R.string.nav_runs,WebRoutes.RUNS);
        route(R.string.status_inbox,"#/inbox");
        command(R.string.menu_theme_short,() -> WorkspaceMenu.toggleTheme(owner));
        command(R.string.menu_language,() -> WorkspaceMenu.toggleLanguage(owner));
        if (!owner.session.isReadOnly()) command(R.string.wi_import, () -> WorkspaceImport.show(owner));
        route(R.string.menu_export,"#/export");
        route(R.string.global_search,"#/search");
        command(R.string.switch_project,owner::openProjectSwitcher);
    }

    private void command(int label,Runnable run) { commands.add(new Entry(owner.getString(label),run)); }

    private void route(int label,String route) { command(label, WorkspaceMenu.openRun(owner, route)); }

    void show() {
        list.setOnItemClickListener((parent,v,index,id) -> choose(index));
        list.setOnItemLongClickListener((parent,v,index,id) -> {
            JSONObject unit=shown.get(index).unit;
            if(unit==null) return false;
            NodeMenu.show(owner,v,unit,true);
            return true;
        });
        query.setOnKeyListener((v, code, event) -> {
            if (event.getAction() != KeyEvent.ACTION_DOWN) return false;
            if (code == KeyEvent.KEYCODE_ESCAPE) {
                sheet.dismiss();
                return true;
            }
            if (shown.isEmpty()) return false;
            if (code == KeyEvent.KEYCODE_DPAD_DOWN || code == KeyEvent.KEYCODE_DPAD_UP) {
                int delta = code == KeyEvent.KEYCODE_DPAD_DOWN ? 1 : -1;
                active = Math.max(0, Math.min(shown.size() - 1, active + delta));
                list.smoothScrollToPosition(active);
                adapter.notifyDataSetChanged();
                return true;
            }
            if (code == KeyEvent.KEYCODE_M && event.isAltPressed() && shown.get(active).unit != null) {
                String uid = shown.get(active).unit.optString("uid");
                sheet.dismiss();
                owner.startActivity(GraphActivity.map(owner).putExtra("locate", uid));
                return true;
            }
            return false;
        });
        query.setOnEditorActionListener((v,action,event) -> {
            if (action != EditorInfo.IME_ACTION_SEARCH && (event == null || event.getKeyCode()!=KeyEvent.KEYCODE_ENTER
                    || event.getAction()!=KeyEvent.ACTION_DOWN)) return false;
            choose(active);return true;
        });
        query.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s,int start,int count,int after) {}
            @Override public void onTextChanged(CharSequence s,int start,int before,int count) { search(s.toString().trim()); }
            @Override public void afterTextChanged(Editable e) {}
        });
        sheet.setOnDismissListener(d -> {
            generation++;
            if (pending!=null) query.removeCallbacks(pending);
        });
        search("");
        sheet.show();
        query.requestFocus();
    }

    private void choose(int index) {
        if (index<0 || index>=shown.size()) return;
        Entry item=shown.get(index);
        sheet.dismiss();item.choose.run();
    }

    private void search(String value) {
        int ticket=++generation;
        active = 0;
        if (pending!=null) query.removeCallbacks(pending);
        String lower=value.toLowerCase(Locale.ROOT);
        shown.clear();
        for(Entry cmd:commands) if(cmd.title.toLowerCase(Locale.ROOT).contains(lower)) shown.add(cmd);
        repaint();
        if (lower.isEmpty()) return;
        pending=() -> Async.run(owner, Async.get(owner.api, "/api/units?q="+ArkClient.enc(value)+"&limit=8&facets=0"),
                data -> {
                    if(ticket!=generation || !sheet.isShowing()) return;
                    for(JSONObject unit:SessionThread.objects(data.optJSONArray("items"))) {
                        String uid=unit.optString("uid");
                        Entry item=new Entry(uid+" · "+unit.optString("title"),
                                Async.start(owner, NodeActivity.intent(owner,uid)));
                        item.unit=unit;shown.add(item);
                    }
                    repaint();
                },error -> { if (ticket==generation && error.isSignedOut()) owner.toastError(error); });
        query.postDelayed(pending,160);
    }

    private void repaint() {
        empty.setVisibility(shown.isEmpty() ? View.VISIBLE : View.GONE);
        adapter.notifyDataSetChanged();
    }
}
