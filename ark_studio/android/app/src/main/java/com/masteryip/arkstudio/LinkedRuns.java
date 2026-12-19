/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;

/** Sessions attached to a unit, including secondary links made after launch. */
final class LinkedRuns {
    static Button addButton(BaseActivity a, LinearLayout content, String uid) {
        Button button = Ui.button(a, a.getString(R.string.linked_sessions), false, false);
        content.addView(button);
        button.setOnClickListener(v -> {
            button.setEnabled(false);
            Async.run(a, Async.get(a.api, "/api/agent-sessions"), result -> {
                button.setEnabled(true);
                List<JSONObject> matches = Transcript.sortSessions(result.optJSONArray("sessions"));
                matches.removeIf(s -> !Transcript.linkedTo(s, uid) || s.optString("id").isEmpty());
                if (matches.isEmpty()) {
                    new ArkDialogs.Platform(a)
                            .setTitle(R.string.linked_sessions)
                            .setMessage(R.string.no_linked_sessions)
                            .setNegativeButton(R.string.cancel, null)
                            .show();
                } else {
                    ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.linked_sessions);
                    for (int i = 0; i < matches.size(); i++) {
                        JSONObject s = matches.get(i);
                        String id = s.optString("id");
                        String title = s.optString("title", id);
                        String sub = RunActivity.statusLabel(a, Transcript.shownStatus(s)) + " · " + id;
                        sheet.add(ActionSheet.Item.of(
                                        "session_" + i,
                                        title,
                                        0,
                                        0,
                                        com.masteryip.arkstudio.ui.Async.start(a, RunActivity.intent(a, id, s.optString("title"))))
                                .withSubtitle(sub));
                    }
                    sheet.show();
                }
            }, Async.enableOnFail(button, a));
        });
        return button;
    }

    /** Lightweight Auto-Research status strip, round list & Pause/Stop controls (D-0547 Option A). */
    static void attachAutoResearch(BaseActivity a, LinearLayout content, String uid, String type) {
        if (!"task".equals(type) && !"experiment".equals(type)) return;
        LinearLayout card = Ui.card(a);
        card.setVisibility(View.GONE);
        content.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
        Async.run(a, Async.get(a.api, "/api/units/" + ArkClient.enc(uid) + "/auto-research"),
                res -> bindAutoResearch(a, card, uid, res), Async.ignoreErr());
    }

    private static void bindAutoResearch(BaseActivity a, LinearLayout card, String uid, JSONObject data) {
        JSONObject run = data != null ? data.optJSONObject("run") : null;
        if (run == null || !data.optBoolean("enabled", false)) return;
        card.setVisibility(View.VISIBLE);
        JSONObject cfg = run.optJSONObject("config");
        JSONObject bud = cfg != null ? cfg.optJSONObject("budget") : null;
        String status = run.optString("status", "idle");
        double inc = run.optDouble("incumbent_score", 0);
        card.addView(Ui.title(a, a.getString(R.string.ar_strip_title, run.optInt("current_round", 0), bud != null ? bud.optInt("max_rounds", 10) : 10)));
        card.addView(Ui.small(a, (cfg != null ? cfg.optString("metric", "score") : "score") + " " + round3(inc) + " · S* " + round3(run.optDouble("best_score", inc)) + " · " + status));
        String stopReason = run.optString("stop_reason", "");
        if (!stopReason.isEmpty()) card.addView(Ui.small(a, stopReason));
        if (!"stopped".equals(status) && !"completed".equals(status) && !a.session.isReadOnly()) {
            boolean paused = "paused".equals(status) || "waiting_human".equals(status);
            LinearLayout row = Ui.row(a);
            card.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 2));
            View.OnClickListener click = v -> {
                v.setEnabled(false);
                Async.run(a, Async.post(a.api, "/api/units/" + ArkClient.enc(uid) + "/auto-research/" + v.getTag(), new JSONObject()),
                        Links.reloadDone(a), Async.enableOnFail(v, a));
            };
            Button toggle = Ui.button(a, a.getString(paused ? R.string.ar_resume : R.string.ar_pause), paused, false);
            toggle.setTag(paused ? "resume" : "pause");
            toggle.setOnClickListener(click);
            row.addView(toggle, Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0));
            ((LinearLayout.LayoutParams) toggle.getLayoutParams()).weight = 1;
            Button stop = Ui.button(a, a.getString(R.string.ar_stop), false, true);
            stop.setTag("stop");
            stop.setOnClickListener(click);
            row.addView(stop, Ui.lp(0, Ui.WRAP, 1));
        }
        JSONArray rounds = data.optJSONArray("rounds");
        if (rounds == null) return;
        for (int i = rounds.length() - 1, min = Math.max(0, rounds.length() - 6); i >= min; i--) {
            JSONObject rd = rounds.optJSONObject(i);
            if (rd == null) continue;
            int idx = rd.optInt("round_index", i + 1);
            TextView tv = Ui.small(a, "R" + idx + " · " + rd.optString("verdict", "pending")
                    + (rd.has("score") && !rd.isNull("score") ? " · " + round3(rd.optDouble("score")) : ""));
            String sid = rd.optString("session_id", "");
            if (!sid.isEmpty()) tv.setOnClickListener(Async.startClick(a, RunActivity.intent(a, sid, "R" + idx)));
            card.addView(tv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
        }
    }

    private static String round3(double v) {
        return Double.isNaN(v) || Double.isInfinite(v) ? "—" : String.valueOf(Math.round(v * 1000.0) / 1000.0);
    }
}
