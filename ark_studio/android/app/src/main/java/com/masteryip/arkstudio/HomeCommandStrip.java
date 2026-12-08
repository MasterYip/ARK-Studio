/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.SharedPreferences;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.HomeBoardCompactFormat;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.function.Consumer;

/**
 * Top command strip for New Home & Global MyBoard (T-0257 Phases 2 & 3):
 * Health badge, unread/total summary, Action Bar / Metrics Grid toggle (persisted in prefs),
 * 2×3 touch pills (>= 44dp, unread/total ratio), and collapsible 14-day Rhythm bar.
 */
final class HomeCommandStrip extends LinearLayout {
    private static final String PREFS = "home_pulse_prefs";
    private static final String KEY_MODE = "cmd_mode";
    private static final String MODE_ACTION = "action-strip";
    private static final String MODE_GRID = "health-grid";

    private final BaseActivity a;
    private final JSONObject dashboard;
    private final JSONObject stats;
    private final boolean compact;
    private final Consumer<String> onSelectKind;
    private final SharedPreferences prefs;

    private HomePulseModel pulse;
    private String mode;
    private boolean rhythmExpanded;

    HomeCommandStrip(
            BaseActivity a,
            HomePulseModel pulse,
            JSONObject dashboard,
            JSONObject stats,
            boolean compact,
            Consumer<String> onSelectKind) {
        super(a);
        this.a = a;
        this.pulse = pulse;
        this.dashboard = dashboard;
        this.stats = stats;
        this.compact = compact;
        this.onSelectKind = onSelectKind;
        this.prefs = a.getSharedPreferences(PREFS, 0);
        this.mode = compact ? MODE_ACTION : prefs.getString(KEY_MODE, MODE_ACTION);
        if (!MODE_GRID.equals(this.mode)) this.mode = MODE_ACTION;
        this.rhythmExpanded = a.getResources().getConfiguration().screenWidthDp > 760;
        setOrientation(VERTICAL);
        paint();
    }

    /** Reconciles Needs breakdown counts in-place without tearing down the rest of Home. */
    void updateNeeds(HomePulseModel.NeedsBreakdown breakdown) {
        if (breakdown == null || pulse == null) return;
        pulse = pulse.withNeeds(breakdown);
        paint();
    }

    static TextView healthBadge(Context c, HomePulseModel.Health health) {
        int labelRes;
        int fg;
        int bg;
        switch (health == null ? HomePulseModel.Health.IDLE : health) {
            case ALERT:
                labelRes = R.string.pulse_health_alert;
                fg = Ui.danger(c);
                bg = Ui.dangerSoft(c);
                break;
            case ATTENTION:
                labelRes = R.string.pulse_health_attention;
                fg = Ui.warn(c);
                bg = Ui.warnSoft(c);
                break;
            case HEALTHY:
                labelRes = R.string.pulse_health_healthy;
                fg = Ui.ok(c);
                bg = Ui.okSoft(c);
                break;
            default:
                labelRes = R.string.pulse_health_idle;
                fg = Ui.muted(c);
                bg = Ui.codeBg(c);
                break;
        }
        return Ui.chip(c, "● " + c.getString(labelRes), fg, bg);
    }

    private void paint() {
        removeAllViews();
        if (pulse == null) return;

        LinearLayout container = compact ? Ui.column(a) : Ui.card(a);
        if (!compact) {
            container.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        }

        HomePulseModel.NeedsBreakdown nb = pulse.needs;

        // Header row: health badge + unread/total summary + (optional) mode toggle
        if (!compact) {
            LinearLayout head = Ui.row(a);
            head.addView(healthBadge(a, pulse.health));
            String summaryText;
            if (nb.unread > 0) {
                summaryText = a.getString(R.string.pulse_summary_unread, nb.unread, nb.total);
            } else if (nb.total > 0) {
                summaryText = a.getString(R.string.pulse_summary_total, nb.total);
            } else {
                summaryText = a.getString(R.string.pulse_summary_clear);
            }
            TextView summary = Ui.oneLine(Ui.label(a, summaryText, 12.5f,
                    nb.unread > 0 ? Ui.warn(a) : Ui.muted(a), nb.unread > 0));
            head.addView(summary, Ui.lp(0, Ui.WRAP, 1));

            if (a instanceof ShellActivity && dashboard != null) {
                head.addView(modeToggle());
            }
            container.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }

        // Body: Action Strip (2x3 pills) or Metrics Grid (HomePulse 6 KPIs)
        if (MODE_GRID.equals(mode) && !compact && a instanceof ShellActivity) {
            container.addView(HomePulse.tiles((ShellActivity) a, dashboard, stats));
        } else {
            container.addView(actionGrid(nb));
        }

        // Collapsible 14-day Rhythm bar (Home only, when dashboard has days)
        JSONArray days = (!compact && dashboard != null && a instanceof ShellActivity)
                ? dashboard.optJSONArray("days") : null;
        if (days != null && days.length() > 0) {
            LinearLayout toggleRow = Ui.row(a);
            toggleRow.setMinimumHeight(Ui.dp(a, 36));
            toggleRow.setPadding(Ui.dp(a, 2), Ui.dp(a, 4), Ui.dp(a, 2), 0);
            TextView toggleLabel = Ui.mediumLabel(a,
                    (rhythmExpanded ? "▾ " : "▸ ")
                            + a.getString(rhythmExpanded ? R.string.pulse_rhythm_hide : R.string.pulse_rhythm_show),
                    12f, Ui.muted(a));
            toggleRow.addView(toggleLabel, Ui.lp(0, Ui.WRAP, 1));
            Ui.clickable(toggleRow, v -> {
                rhythmExpanded = !rhythmExpanded;
                paint();
            });
            container.addView(toggleRow);
            if (rhythmExpanded) {
                container.addView(HomePulse.trend((ShellActivity) a, days),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
            }
        }

        addView(container, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View modeToggle() {
        LinearLayout seg = Ui.row(a);
        seg.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
        seg.setPadding(Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 2));
        seg.addView(modeChip(MODE_ACTION, R.string.pulse_mode_action));
        seg.addView(modeChip(MODE_GRID, R.string.pulse_mode_grid));
        return seg;
    }

    private View modeChip(String target, int labelRes) {
        boolean active = target.equals(mode);
        TextView chip = Ui.oneLine(Ui.label(a, a.getString(labelRes), 11.5f,
                active ? Ui.color(a, R.color.ark_link) : Ui.muted(a), active));
        chip.setGravity(Gravity.CENTER);
        chip.setMinHeight(Ui.dp(a, 30));
        chip.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
        if (active) chip.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 6));
        Ui.clickable(chip, v -> {
            if (target.equals(mode)) return;
            mode = target;
            prefs.edit().putString(KEY_MODE, mode).apply();
            paint();
        });
        return chip;
    }

    private LinearLayout actionGrid(HomePulseModel.NeedsBreakdown nb) {
        LinearLayout grid = Ui.column(a);
        int cols = HomeBoardCompactFormat.needsColumns(
                compact, a.getResources().getConfiguration().screenWidthDp);
        PillSpec[] specs = {
                new PillSpec("approval", R.string.pulse_kind_approval, R.drawable.ic_pulse_check,
                        nb.approvalUnread, nb.approval),
                new PillSpec("acceptance", R.string.pulse_kind_acceptance, R.drawable.ic_web_layers,
                        nb.acceptanceUnread, nb.acceptance),
                new PillSpec("decision", R.string.pulse_kind_decision, R.drawable.ic_web_decision,
                        nb.decisionUnread, nb.decision),
                new PillSpec("replies", R.string.pulse_kind_replies, R.drawable.ic_web_message,
                        nb.repliesUnread, nb.repliesTotal),
                new PillSpec("assigned", R.string.pulse_kind_assigned, R.drawable.ic_web_user,
                        nb.assignedUnread, nb.assigned),
                new PillSpec("session", R.string.pulse_kind_agent, R.drawable.ic_web_play,
                        nb.agentUnread, nb.agent),
        };
        int hGap = Ui.dp(a, compact ? 5 : 6);
        int vGap = Ui.dp(a, compact ? 2.5f : 3);
        LinearLayout row = null;
        for (int i = 0; i < specs.length; i++) {
            int col = i % cols;
            if (col == 0) {
                row = Ui.row(a);
                grid.addView(row);
            }
            LinearLayout.LayoutParams lp = Ui.lp(0, Ui.WRAP, 1f);
            lp.setMargins(0, vGap, col == cols - 1 ? 0 : hGap, vGap);
            row.addView(actionPill(specs[i]), lp);
        }
        return grid;
    }

    private View actionPill(PillSpec spec) {
        boolean hasUnread = spec.unread > 0;
        boolean hasAny = spec.total > 0;
        LinearLayout pill = Ui.row(a);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        pill.setMinimumHeight(Ui.dp(a, compact ? 36 : 44));
        pill.setPadding(
                Ui.dp(a, compact ? 7.5f : 9),
                Ui.dp(a, compact ? 5 : 6),
                Ui.dp(a, compact ? 7.5f : 9),
                Ui.dp(a, compact ? 5 : 6));
        int fill = hasUnread ? Ui.warnSoft(a) : Ui.codeBg(a);
        int stroke = hasUnread ? Ui.warn(a) : Ui.border(a);
        pill.setBackground(Ui.rounded(fill, stroke, a, compact ? 8 : 9));

        ImageView icon = new ImageView(a);
        icon.setImageResource(spec.icon);
        icon.setColorFilter(hasUnread ? Ui.warn(a) : (hasAny ? Ui.text(a) : Ui.muted(a)));
        int iconDp = Ui.dp(a, compact ? 12.5f : 14);
        pill.addView(icon, Ui.margins(a, iconDp, iconDp, 0, 0, compact ? 4 : 6, 0));

        TextView label = Ui.oneLine(Ui.mediumLabel(a, a.getString(spec.labelRes),
                compact ? 11.5f : 12.5f, hasAny ? Ui.text(a) : Ui.muted(a)));
        pill.addView(label, Ui.lp(0, Ui.WRAP, 1));

        String ratio = HomeBoardCompactFormat.formatRatio(spec.unread, spec.total);

        if (hasUnread) {
            pill.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        }
        TextView count = Ui.oneLine(Ui.label(a, ratio, compact ? 12f : 12.5f,
                hasUnread ? Ui.warn(a) : (hasAny ? Ui.text(a) : Ui.muted(a)), hasUnread || hasAny));
        pill.addView(count);

        if (onSelectKind != null) {
            Ui.clickable(pill, v -> onSelectKind.accept(spec.kind));
        }
        return pill;
    }

    private static final class PillSpec {
        final String kind;
        final int labelRes, icon, unread, total;

        PillSpec(String kind, int labelRes, int icon, int unread, int total) {
            this.kind = kind;
            this.labelRes = labelRes;
            this.icon = icon;
            this.unread = unread;
            this.total = total;
        }
    }
}
