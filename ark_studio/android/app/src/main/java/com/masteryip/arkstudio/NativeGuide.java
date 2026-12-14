/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ProgressBar;

import com.masteryip.arkstudio.ui.Ui;

import org.json.*;

final class NativeGuide {
    static final String STEP = "ark.nativeGuide.step";
    private static final int[] TITLES = {
        R.string.guide_tour_loop_capture_title,
        R.string.guide_tour_loop_plan_title,
        R.string.guide_tour_loop_evidence_title,
        R.string.guide_tour_loop_execute_title,
        R.string.guide_tour_loop_review_title
    };
    private static final int[] BODIES = {
        R.string.guide_tour_loop_capture_body,
        R.string.guide_tour_loop_plan_body,
        R.string.guide_tour_loop_evidence_body,
        R.string.guide_tour_loop_execute_body,
        R.string.guide_tour_loop_review_body
    };

    private NativeGuide() {}

    private static int bounded(int step) {
        return Math.max(0, Math.min(TITLES.length - 1, step));
    }

    private static String account(BaseActivity a) {
        return a.session.serverUrl + "|" + a.session.user;
    }

    static void settings(WorkspaceSettingsActivity a) {
        a.content.addView(Ui.body(a, a.getString(R.string.guide_tour_loop_settings_hint)));
        a.button(R.string.guide_tour_restart, () -> navigate(a, 0));
        a.button(
                R.string.guide_tour_resume,
                () ->
                        a.call(
                                com.masteryip.arkstudio.ui.Async.get(a.api, "/api/me"),
                                result -> {
                                    JSONObject profile = result.optJSONObject("profile");
                                    JSONObject prefs =
                                            profile == null ? null : profile.optJSONObject("prefs");
                                    JSONObject state =
                                            prefs == null ? null : prefs.optJSONObject("guidance");
                                    navigate(
                                            a,
                                            state == null
                                                    ? a.getSharedPreferences("guide", 0)
                                                            .getInt(account(a), 0)
                                                    : state.optInt("step"));
                                }));
    }

    private static void save(BaseActivity a, int step, String status, Runnable then) {
        a.getSharedPreferences("guide", 0).edit().putInt(account(a), step).apply();
        if (a.session.isReadOnly()) {
            then.run();
            return;
        }
        a.call(
                () ->
                        a.api.patch(
                                "/api/me",
                                new JSONObject()
                                        .put(
                                                "prefs",
                                                new JSONObject()
                                                        .put(
                                                                "guidance",
                                                                new JSONObject()
                                                                        .put("step", step)
                                                                        .put("status", status)))),
                com.masteryip.arkstudio.ui.Async.then(then));
    }

    private static void navigate(BaseActivity a, int raw) {
        int index = bounded(raw);
        save(
                a,
                index,
                "paused",
                () -> {
                    Intent to;
                    switch (index) {
                        case 1:
                            to = ResearchActivity.intent(a, "#/research/ideas");
                            break;
                        case 2:
                            to = GraphActivity.map(a);
                            break;
                        case 3:
                            to = ShellActivity.intent(a, ShellActivity.TAB_TASKS);
                            break;
                        default:
                            to = ShellActivity.intent(a, ShellActivity.TAB_HOME);
                    }
                    to.setFlags(0).putExtra(STEP, index);
                    if (a.getIntent().hasExtra(STEP)) a.finish();
                    a.startActivity(to);
                });
    }

    static void show(BaseActivity a, int raw) {
        int index = bounded(raw);
        if (a.root.findViewWithTag(STEP) != null) return;
        LinearLayout card = Ui.card(a);
        card.setTag(STEP);
        card.addView(
                Ui.small(a, a.getString(R.string.guide_tour_progress, index + 1, TITLES.length)));
        ProgressBar progress = new ProgressBar(a, null, android.R.attr.progressBarStyleHorizontal);
        progress.setMax(TITLES.length);
        progress.setProgress(index + 1);
        card.addView(progress);
        card.addView(Ui.heading(a, a.getString(TITLES[index])));
        card.addView(Ui.body(a, a.getString(BODIES[index])));
        LinearLayout bar = Ui.row(a);
        card.addView(bar);
        if (index > 0) control(a, bar, R.string.guide_tour_back, () -> navigate(a, index - 1));
        control(
                a,
                bar,
                R.string.guide_tour_pause,
                () -> {
                    a.getIntent().removeExtra(STEP);
                    a.root.removeView(card);
                });
        boolean last = index == TITLES.length - 1;
        control(
                a,
                bar,
                last ? R.string.guide_tour_finish : R.string.guide_tour_next,
                () -> {
                    if (!last) {
                        navigate(a, index + 1);
                        return;
                    }
                    save(
                            a,
                            index,
                            "completed",
                            () -> {
                                a.getIntent().removeExtra(STEP);
                                a.root.removeView(card);
                                if ("ark-demo".equals(a.session.projectId))
                                    a.call(
                                            com.masteryip.arkstudio.ui.Async.get(a.api, 
                                                            "/api/units?tags=tutorial%3Atopic&limit=10&slim=1"),
                                            reply -> {
                                                JSONArray units = reply.optJSONArray("items");
                                                if (units == null)
                                                    units = reply.optJSONArray("units");
                                                for (JSONObject u : ResearchModel.rows(units))
                                                    if ("topic".equals(u.optString("type"))) {
                                                        a.startActivity(
                                                                ResearchActivity.topic(
                                                                        a, u.optString("uid")));
                                                        break;
                                                    }
                                            });
                            });
                });
        a.root.addView(card);
    }

    private static void control(BaseActivity a, LinearLayout bar, int label, Runnable action) {
        Button button =
                Ui.button(
                        a,
                        a.getString(label),
                        label == R.string.guide_tour_next || label == R.string.guide_tour_finish,
                        false);
        button.setTextSize(12);
        button.setMinWidth(0);
        button.setMinimumWidth(0);
        button.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(action));
        bar.addView(button, Ui.lp(0, Ui.WRAP, 1));
    }
}
