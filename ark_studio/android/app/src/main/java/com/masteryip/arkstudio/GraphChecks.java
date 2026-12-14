/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Dialog;
import android.graphics.Color;
import android.graphics.Rect;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;

/** Mobile graph-check drawer shared by Map and the task board. */
final class GraphChecks {
    private final BaseActivity owner;
    private final Dialog drawer;
    private final LinearLayout tabs, body;
    private int generation;
    private boolean apiPage;

    static void show(BaseActivity owner) { new GraphChecks(owner); }

    private GraphChecks(BaseActivity a) {
        owner = a;
        drawer = new Dialog(a);
        drawer.requestWindowFeature(Window.FEATURE_NO_TITLE);
        LinearLayout root = Ui.column(a);
        root.setBackgroundColor(Ui.color(a, R.color.ark_modal));
        LinearLayout head = Ui.row(a);
        head.setPadding(Ui.dp(a,14), Ui.dp(a,8), Ui.dp(a,8), Ui.dp(a,6));
        head.addView(Ui.chip(a, "✓", Ui.accent(a), Ui.accentSoft(a)));
        LinearLayout names = Ui.column(a);
        names.addView(Ui.label(a,a.getString(R.string.board_graph_checks),15,Ui.text(a),true));
        names.addView(Ui.small(a,a.getString(R.string.checks_local)));
        LinearLayout.LayoutParams namesSize = Ui.lp(0,Ui.WRAP,1);
        namesSize.setMarginStart(Ui.dp(a,8));
        head.addView(names,namesSize);
        TextView close = Ui.label(a,"×",22,Ui.muted(a),false);
        close.setGravity(Gravity.CENTER);
        close.setContentDescription(a.getString(R.string.ark_dialog_close));
        Ui.clickable(close,Async.dismiss(drawer));
        head.addView(close,Ui.lp(Ui.dp(a,44),Ui.dp(a,44)));
        root.addView(head);
        tabs=Ui.row(a);
        tabs.setPadding(Ui.dp(a,14),0,0,Ui.dp(a,8));
        root.addView(tabs);
        root.addView(Ui.divider(a));
        ScrollView scroll = new ScrollView(a);
        body=Ui.column(a);
        int pad=Ui.dp(a,14);
        body.setPadding(pad,pad,pad,pad);
        scroll.addView(body);
        root.addView(scroll,Ui.lp(Ui.MATCH,0,1));
        drawer.setContentView(root);
        drawer.show();
        Window window=drawer.getWindow();
        if (window != null) {
            window.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            window.setGravity(Gravity.TOP|Gravity.END);
            int[] position=new int[2];
            a.stage.getLocationOnScreen(position);
            Rect bounds=new Rect();
            a.getWindow().getDecorView().getWindowVisibleDisplayFrame(bounds);
            int header=Math.max(0,position[1]-bounds.top);
            WindowManager.LayoutParams lp=window.getAttributes();
            lp.y=header;
            lp.width=Math.min(bounds.width(), Ui.dp(a,480));
            lp.height=Math.max(Ui.dp(a,160),bounds.height()-header);
            lp.dimAmount=.45f;
            window.setAttributes(lp);
        }
        render(false);
    }

    private void render(boolean api) {
        apiPage=api;
        int request=++generation;
        tabs.removeAllViews();
        tab(R.string.checks_insights,false);
        tab(R.string.checks_api,true);
        body.removeAllViews();
        if (api) {
            body.addView(Ui.body(owner,owner.getString(R.string.checks_api_hint)));
            Button access=Ui.button(owner,owner.getString(R.string.checks_tokens),false,false);
            access.setOnClickListener(v->{
                drawer.dismiss();
                owner.startActivity(WorkspaceSettingsActivity.intent(owner,"#/settings?settings=agentAccess"));
            });
            body.addView(access);
            TextView endpoints=Ui.small(owner,"GET  /api/agent/v1/context\nGET  /api/agent/v1/units?type=task&status=active\nPOST /api/agent/v1/units\nPATCH /api/agent/v1/units/{id}\nPOST /api/agent/v1/links");
            endpoints.setTypeface(Typeface.MONOSPACE);
            endpoints.setTextIsSelectable(true);
            body.addView(endpoints);
            return;
        }
        Button refresh=Ui.button(owner,owner.getString(R.string.checks_refresh),false,false);
        refresh.setOnClickListener(v->render(false));
        body.addView(refresh,Ui.lp(Ui.WRAP,Ui.WRAP));
        Async.run(owner,()->owner.api.get("/api/assistant/insights"), reply->{
            if (!drawer.isShowing() || request!=generation) return;
            JSONArray list=reply.optJSONArray("insights");
            if(list==null || list.length()==0) body.addView(Ui.small(owner,owner.getString(R.string.board_no_insights)));
            for(int i=0;list!=null && i<list.length();i++) {
                JSONObject item=list.optJSONObject(i);
                if(item!=null) insight(item);
            }
        }, e->{ if (drawer.isShowing() && request==generation) body.addView(Ui.small(owner,e.getMessage())); });
    }

    private void tab(int label, boolean api) {
        TextView tab=Ui.label(owner,owner.getString(label),13,api==apiPage?Ui.accent(owner):Ui.muted(owner),api==apiPage);
        tab.setGravity(Gravity.CENTER);
        tab.setPadding(Ui.dp(owner,11),0,Ui.dp(owner,11),0);
        if(api==apiPage) tab.setBackground(Ui.rounded(Ui.accentSoft(owner),0,owner,6));
        Ui.clickable(tab,v->render(api)); tabs.addView(tab,Ui.lp(Ui.WRAP,Ui.dp(owner,38)));
    }

    private void insight(JSONObject item) {
        LinearLayout card=Ui.card(owner);
        String severity=item.optString("severity");
        LinearLayout meta=Ui.row(owner);
        int ink="high".equals(severity)?Ui.danger(owner):"medium".equals(severity)?Ui.warn(owner):Ui.muted(owner);
        meta.addView(Ui.chip(owner, Labels.of(owner,severity), ink, Ui.codeBg(owner)));
        meta.addView(Ui.small(owner,"  "+item.optString("kind").replace('-',' ')));
        card.addView(meta);
        card.addView(Ui.label(owner,item.optString("title"),14,Ui.text(owner),true));
        card.addView(Ui.small(owner,item.optString("detail")));
        LinearLayout actions=Ui.row(owner);
        JSONArray ops=item.optJSONArray("ops");
        if(!owner.session.isReadOnly() && ops!=null && ops.length()>0) {
            Button apply=Ui.button(owner,owner.getString(R.string.checks_apply),false,false);
            apply.setOnClickListener(v->{
                apply.setEnabled(false);
                Async.run(owner,()->owner.api.post("/api/assistant/apply",new JSONObject().put("insight",item)), done->{
                    owner.reload();
                    if(drawer.isShowing()) render(false);
                }, e->{apply.setEnabled(true);owner.toastError(e);});
            });
            actions.addView(apply);
        }
        JSONArray ids=item.optJSONArray("unit_ids");
        if(ids!=null && ids.length()>0) {
            Button open=Ui.button(owner,owner.getString(R.string.open),false,false);
            open.setOnClickListener(v->{drawer.dismiss();owner.startActivity(NodeActivity.intent(owner,ids.optString(0)));});
            actions.addView(open);
        }
        card.addView(actions);body.addView(card);
    }
}
