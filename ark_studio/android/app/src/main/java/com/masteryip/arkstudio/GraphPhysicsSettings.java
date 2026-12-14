/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.SeekBar;
import android.widget.TextView;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONObject;

/** Personal Force parameters use the control curves in web/js/physics.js. */
final class GraphPhysicsSettings {
    private static final String[] KEYS={"repulsion","distance","gravity","damping"};
    private static final double[] MAX={16000,320,.02,1};
    private static final double[] DEFAULT={3286.064,0,.011506123058542407,.30};
    private static final int[] LABELS={R.string.web_settings_repulsion,R.string.web_settings_distance,
            R.string.web_settings_gravity,R.string.web_settings_damping};
    private static final int[] HINTS={R.string.web_settings_repulsion_hint,R.string.web_settings_distance_hint,
            R.string.web_settings_gravity_hint,R.string.web_settings_damping_hint};
    private final WorkspaceSettingsActivity owner;

    GraphPhysicsSettings(WorkspaceSettingsActivity activity) { owner=activity; }

    void load() {
        owner.load("/api/project/settings",project -> {
            JSONObject settings=project.optJSONObject("settings");
            JSONObject base=settings==null ? null : settings.optJSONObject("graph");
            owner.load("/api/me",user -> {
                JSONObject profile=user.optJSONObject("profile");
                JSONObject prefs=profile==null ? null : profile.optJSONObject("prefs");
                JSONObject appearance=prefs==null ? null : prefs.optJSONObject("appearance");
                JSONObject mine=appearance==null ? null : appearance.optJSONObject("graph");
                draw(mine!=null ? mine : base);
            });
        });
    }

    static double curve(int i,double value) {
        if (i==0) return Math.cbrt(value);
        if (i==2) return -Math.cbrt(1/(value+MAX[i]/124));
        return value;
    }

    static double raw(int i,int progress) {
        if (progress<=0) return 0;
        if (progress>=100) return MAX[i];
        double point=curve(i,0)+(curve(i,MAX[i])-curve(i,0))*progress/100;
        if (i==0) return point*point*point;
        if (i==2) return -1/(point*point*point)-MAX[i]/124;
        return point;
    }

    private void draw(JSONObject base) {
        double[] values=new double[KEYS.length];
        boolean[] changed = new boolean[KEYS.length];
        LinearLayout card=Ui.card(owner);
        owner.content.addView(card);
        Button save=Ui.button(owner,owner.getString(R.string.prefs_save),true,false);
        for(int i=0;i<KEYS.length;i++) {
            final int index=i;
            double value=Math.max(0,Math.min(MAX[i],base==null ? DEFAULT[i] : base.optDouble(KEYS[i],DEFAULT[i])));
            values[i]=value;
            card.addView(Ui.label(owner,owner.getString(LABELS[i]),15,Ui.text(owner),true));
            card.addView(Ui.small(owner,owner.getString(HINTS[i])));
            SeekBar slider=new SeekBar(owner);
            slider.setMax(100);
            slider.setContentDescription(owner.getString(LABELS[i]));
            slider.setProgress((int)Math.round(100*(curve(i,value)-curve(i,0))/(curve(i,MAX[i])-curve(i,0))));
            slider.setEnabled(!owner.session.isReadOnly());
            TextView number=Ui.small(owner,String.valueOf(slider.getProgress()));
            card.addView(slider);
            card.addView(number);
            slider.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener(){
                @Override public void onProgressChanged(SeekBar bar,int p,boolean fromUser) {
                    if(!fromUser)return;
                    changed[index] = true;
                    values[index]=raw(index,p);number.setText(String.valueOf(p));save.setEnabled(true);
                }
                @Override public void onStartTrackingTouch(SeekBar bar) {}
                @Override public void onStopTrackingTouch(SeekBar bar) {}
            });
        }
        card.addView(save);
        save.setEnabled(false);
        save.setOnClickListener(v -> {
            save.setEnabled(false);
            com.masteryip.arkstudio.ui.Async.run(owner,() -> {
                JSONObject profile = owner.api.getFresh("/api/me").optJSONObject("profile");
                JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
                JSONObject appearance = prefs == null ? null : prefs.optJSONObject("appearance");
                JSONObject graph = appearance == null ? null : appearance.optJSONObject("graph");
                if (graph == null) graph = base == null ? new JSONObject() : new JSONObject(base.toString());
                for (int i = 0; i < KEYS.length; i++) if (changed[i]) graph.put(KEYS[i], values[i]);
                return owner.api.patch("/api/me",new JSONObject().put("prefs",new JSONObject().put("appearance",new JSONObject().put("graph",graph))));
            },Links.reloadDone(owner),com.masteryip.arkstudio.ui.Async.enableOnFail(save, owner));
        });
        Button open=Ui.button(owner,owner.getString(R.string.web_map),false,false);
        open.setOnClickListener(com.masteryip.arkstudio.ui.Async.startClick(owner, GraphActivity.map(owner)));
        owner.content.addView(open);
    }
}
