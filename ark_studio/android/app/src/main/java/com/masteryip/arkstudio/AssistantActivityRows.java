/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;
import static com.masteryip.arkstudio.SessionIcons.Shape.TERMINAL;

import android.animation.Animator;
import android.animation.AnimatorSet;
import android.animation.ObjectAnimator;
import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.animation.LinearInterpolator;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.AssistantStreamModel;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Set;
import java.util.function.BooleanSupplier;

/**
 * Shared Session-style activity row builders, localized Assistant labels, and micro-animations
 * used by {@link AssistantLiveUi} for both live streaming and completed Assistant turns (T-0443).
 */
final class AssistantActivityRows {
    interface UnitOpener {
        void onOpenUnit(String projectId, String projectName, String uid);
    }

    private AssistantActivityRows() {}

    static AssistantStreamModel.Labels androidLabels(Context c) {
        return new AssistantStreamModel.Labels() {
            @Override
            public String thinking() {
                return c.getString(R.string.assistant_phase_thinking);
            }

            @Override
            public String writing() {
                return c.getString(R.string.assistant_phase_writing);
            }

            @Override
            public String stopping() {
                return c.getString(R.string.assistant_stopping);
            }

            @Override
            public String reasoning() {
                return c.getString(R.string.assistant_reasoning);
            }

            @Override
            public String toolRunning(String toolLabel) {
                return c.getString(R.string.assistant_tool_running, toolLabel);
            }

            @Override
            public String toolRunningWithTarget(String toolLabel, String target) {
                return c.getString(R.string.assistant_tool_running_target, toolLabel, target);
            }

            @Override
            public String toolSteps(int count) {
                return c.getString(R.string.assistant_tool_steps, count);
            }

            @Override
            public String toolStepBadge(int stepNumber) {
                return c.getString(R.string.assistant_tool_step_badge, stepNumber);
            }

            @Override
            public String toolFailedCount(int failedCount) {
                return c.getString(R.string.assistant_tool_failed_n, failedCount);
            }

            @Override
            public String listSeparator() {
                return c.getString(R.string.assistant_list_sep);
            }

            @Override
            public String toolName(String rawName) {
                int res = toolNameRes(AssistantStreamModel.toolLabelKey(rawName));
                if (res != 0) return c.getString(res);
                return rawName == null ? "" : rawName;
            }
        };
    }

    private static int toolNameRes(String key) {
        switch (key) {
            case "create_unit": return R.string.assistant_tn_create_unit;
            case "update_unit": return R.string.assistant_tn_update_unit;
            case "link_units": return R.string.assistant_tn_link_units;
            case "search_units": return R.string.assistant_tn_search_units;
            case "dispatch_task": return R.string.assistant_tn_dispatch_task;
            case "get_unit": return R.string.assistant_tn_get_unit;
            case "list_units": return R.string.assistant_tn_list_units;
            case "get_context": return R.string.assistant_tn_get_context;
            case "infohub": return R.string.assistant_tn_infohub;
            case "list_projects": return R.string.assistant_tn_list_projects;
            case "get_neighbors": return R.string.assistant_tn_get_neighbors;
            case "search_docs": return R.string.assistant_tn_search_docs;
            case "read_doc": return R.string.assistant_tn_read_doc;
            case "search_ui": return R.string.assistant_tn_search_ui;
            case "locate_ui": return R.string.assistant_tn_locate_ui;
            case "agent_sessions": return R.string.assistant_tn_agent_sessions;
            case "agent_status": return R.string.assistant_tn_agent_status;
            case "agent_message": return R.string.assistant_tn_agent_message;
            default: return 0;
        }
    }

    /** Renders a completed assistant message's collapsible reasoning row with lazy body inflation. */
    static void addCompletedReasoningSection(
            BaseActivity activity,
            AssistantStreamModel.Labels labels,
            LinearLayout parent,
            String reasoningText,
            String sectionKey,
            Set<String> expandedSections,
            Runnable onToggle) {
        if (reasoningText == null || reasoningText.trim().isEmpty()) return;
        LinearLayout wrap = Ui.column(activity);
        wrap.setBackground(Ui.rounded(
                Ui.color(activity, R.color.ark_secondary_bg), Ui.border(activity), activity, 10));
        wrap.setPadding(Ui.dp(activity, 10), Ui.dp(activity, 4), Ui.dp(activity, 10), Ui.dp(activity, 4));

        LinearLayout header = Ui.row(activity);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setMinimumHeight(Ui.dp(activity, 30));
        ImageView glyph = new ImageView(activity);
        glyph.setImageDrawable(new SessionIcons(activity, SPARKLES, Ui.muted(activity), 14));
        header.addView(glyph, Ui.margins(activity, Ui.dp(activity, 16), Ui.dp(activity, 16), 0, 0, 6, 0));
        header.addView(Ui.mediumLabel(activity, labels.reasoning(), 12f, Ui.muted(activity)),
                Ui.lp(Ui.WRAP, Ui.WRAP));

        String preview = AssistantStreamModel.summarizeReasoning(reasoningText);
        TextView previewView = Ui.oneLine(Ui.label(activity, preview, 11.5f, Ui.faint(activity), false));
        header.addView(previewView, Ui.margins(activity, 0, Ui.WRAP, 6, 0, 6, 0));
        ((LinearLayout.LayoutParams) previewView.getLayoutParams()).weight = 1f;

        boolean initiallyOpen = expandedSections != null && sectionKey != null
                && !sectionKey.isEmpty() && expandedSections.contains(sectionKey);
        TextView chev = Ui.small(activity, initiallyOpen ? "▾" : "▸");
        header.addView(chev, Ui.lp(Ui.WRAP, Ui.WRAP));
        wrap.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout bodyWrap = Ui.column(activity);
        Runnable populateBody = () -> {
            bodyWrap.addView(Ui.divider(activity),
                    Ui.margins(activity, Ui.MATCH, Math.max(1, Ui.dp(activity, 1) / 2), 0, 3, 0, 5));
            LinearLayout bodyRow = Ui.row(activity);
            View rail = new View(activity);
            rail.setBackground(Ui.rounded(Ui.border(activity), 0, activity, 2));
            bodyRow.addView(rail, Ui.lp(Ui.dp(activity, 2), Ui.MATCH));
            TextView bodyTv = Ui.body(activity, reasoningText);
            bodyTv.setTextSize(12.5f);
            bodyTv.setTextColor(Ui.muted(activity));
            bodyRow.addView(bodyTv, Ui.margins(activity, 0, Ui.WRAP, 8, 0, 0, 4));
            ((LinearLayout.LayoutParams) bodyTv.getLayoutParams()).weight = 1f;
            bodyWrap.addView(bodyRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        };
        if (initiallyOpen) {
            populateBody.run();
            bodyWrap.setVisibility(View.VISIBLE);
        } else {
            bodyWrap.setVisibility(View.GONE);
        }
        wrap.addView(bodyWrap, Ui.lp(Ui.MATCH, Ui.WRAP));

        Ui.clickable(header, v -> {
            if (onToggle != null) onToggle.run();
            boolean open = bodyWrap.getVisibility() != View.VISIBLE;
            if (open && bodyWrap.getChildCount() == 0) {
                populateBody.run();
            }
            bodyWrap.setVisibility(open ? View.VISIBLE : View.GONE);
            chev.setText(open ? "▾" : "▸");
            if (expandedSections != null && sectionKey != null && !sectionKey.isEmpty()) {
                if (open) expandedSections.add(sectionKey);
                else expandedSections.remove(sectionKey);
            }
        });
        parent.addView(wrap, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
    }

    /** Renders a completed assistant message's collapsed Session-style tool summary row with lazy step rows. */
    static void addCompletedToolsSection(
            BaseActivity activity,
            AssistantStreamModel.Labels labels,
            LinearLayout parent,
            JSONArray tools,
            String currentProjectId,
            String sectionKey,
            Set<String> expandedSections,
            UnitOpener opener,
            Runnable onToggle) {
        if (tools == null || tools.length() == 0) return;
        List<JSONObject> list = new ArrayList<>(tools.length());
        for (int i = 0; i < tools.length(); i++) {
            JSONObject item = tools.optJSONObject(i);
            if (item != null) list.add(item);
        }
        AssistantStreamModel.ToolHeader header =
                AssistantStreamModel.buildToolHeader(list, false, currentProjectId, labels);
        if (header.empty) return;

        LinearLayout wrap = Ui.column(activity);
        wrap.setBackground(Ui.rounded(
                Ui.color(activity, R.color.ark_secondary_bg), Ui.border(activity), activity, 10));
        wrap.setPadding(Ui.dp(activity, 10), Ui.dp(activity, 5), Ui.dp(activity, 10), Ui.dp(activity, 5));

        LinearLayout head = Ui.row(activity);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.setMinimumHeight(Ui.dp(activity, 32));
        boolean hasFail = header.failedCount > 0;
        ImageView badge = new ImageView(activity);
        badge.setImageDrawable(new SessionIcons(
                activity, TERMINAL, hasFail ? Ui.danger(activity) : Ui.muted(activity), 13));
        badge.setScaleType(ImageView.ScaleType.CENTER);
        badge.setBackground(Ui.rounded(
                hasFail ? Ui.dangerSoft(activity) : Ui.cardColor(activity), 0, activity, 6));
        head.addView(badge, Ui.margins(activity, Ui.dp(activity, 22), Ui.dp(activity, 22), 0, 0, 8, 0));

        LinearLayout titles = Ui.column(activity);
        titles.addView(Ui.oneLine(Ui.mediumLabel(
                activity, header.label, 12f, hasFail ? Ui.danger(activity) : Ui.muted(activity))));
        if (!header.preview.isEmpty()) {
            titles.addView(Ui.oneLine(Ui.label(activity, header.preview, 11f, Ui.faint(activity), false)));
        }
        head.addView(titles, Ui.lp(0, Ui.WRAP, 1f));

        if (!header.failBadge.isEmpty()) {
            TextView failChip = Ui.chip(activity, header.failBadge, Ui.danger(activity), Ui.dangerSoft(activity));
            failChip.setTextSize(10.5f);
            head.addView(failChip, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
        }
        boolean initiallyOpen = expandedSections != null && sectionKey != null
                && !sectionKey.isEmpty() && expandedSections.contains(sectionKey);
        TextView chev = Ui.small(activity, initiallyOpen ? "▾" : "▸");
        head.addView(chev, Ui.lp(Ui.WRAP, Ui.WRAP));
        wrap.addView(head, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout body = Ui.column(activity);
        Runnable populateBody = () -> {
            for (JSONObject step : list) {
                body.addView(Ui.divider(activity),
                        Ui.margins(activity, Ui.MATCH, Math.max(1, Ui.dp(activity, 1) / 2), 0, 4, 0, 4));
                appendToolStepRow(activity, labels, body, step, currentProjectId, opener);
            }
        };
        if (initiallyOpen) {
            populateBody.run();
            body.setVisibility(View.VISIBLE);
        } else {
            body.setVisibility(View.GONE);
        }
        wrap.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));

        Ui.clickable(head, v -> {
            if (onToggle != null) onToggle.run();
            boolean open = body.getVisibility() != View.VISIBLE;
            if (open && body.getChildCount() == 0) {
                populateBody.run();
            }
            body.setVisibility(open ? View.VISIBLE : View.GONE);
            chev.setText(open ? "▾" : "▸");
            if (expandedSections != null && sectionKey != null && !sectionKey.isEmpty()) {
                if (open) expandedSections.add(sectionKey);
                else expandedSections.remove(sectionKey);
            }
        });
        parent.addView(wrap, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
    }

    /** Appends one expandable tool step row showing localized tool name, target args, pass/fail, and UID chip. */
    static void appendToolStepRow(
            BaseActivity activity,
            AssistantStreamModel.Labels labels,
            LinearLayout parent,
            JSONObject step,
            String currentProjectId,
            UnitOpener opener) {
        if (step == null) return;
        boolean running = "running".equals(step.optString("state"));
        boolean ok = step.optBoolean("ok", true);
        String nameLabel = labels.toolName(step.optString("name", ""));
        String target = AssistantStreamModel.describeToolTarget(step, currentProjectId);

        LinearLayout row = Ui.row(activity);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(0, Ui.dp(activity, 2), 0, Ui.dp(activity, 2));

        String markText = running ? "…" : (ok ? "✓" : "✕");
        int markColor = running ? Ui.accent(activity) : (ok ? Ui.ok(activity) : Ui.danger(activity));
        TextView mark = Ui.label(activity, markText, 12f, markColor, true);
        row.addView(mark, Ui.margins(activity, Ui.dp(activity, 14), Ui.WRAP, 0, 0, 6, 0));

        LinearLayout col = Ui.column(activity);
        TextView title = Ui.oneLine(Ui.mediumLabel(
                activity,
                nameLabel,
                12f,
                running ? Ui.accent(activity) : (ok ? Ui.text(activity) : Ui.danger(activity))));
        col.addView(title, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (!target.isEmpty()) {
            TextView sub = Ui.oneLine(Ui.label(activity, target, 11f, Ui.muted(activity), false));
            sub.setTypeface(Typeface.MONOSPACE);
            col.addView(sub, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        row.addView(col, Ui.lp(0, Ui.WRAP, 1f));

        if (running) {
            TextView chip = Ui.chip(
                    activity,
                    activity.getString(R.string.assistant_tool_status_running),
                    Ui.accent(activity),
                    Ui.accentSoft(activity));
            chip.setTextSize(10f);
            row.addView(chip, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        } else if (!ok) {
            TextView chip = Ui.chip(
                    activity,
                    activity.getString(R.string.assistant_tool_status_failed),
                    Ui.danger(activity),
                    Ui.dangerSoft(activity));
            chip.setTextSize(10f);
            row.addView(chip, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        parent.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));

        JSONObject result = step.optJSONObject("result");
        if (result == null || result.optString("uid").isEmpty()) return;
        String uid = result.optString("uid");
        JSONObject project = result.optJSONObject("project");
        String pid = project == null ? currentProjectId : project.optString("id", currentProjectId);
        String pname = project == null
                ? (activity.session == null ? pid : activity.session.projectName)
                : project.optString("name", pid);
        String chipText = (currentProjectId != null && currentProjectId.equals(pid))
                ? uid
                : (pname + " · " + uid);
        TextView ref = Ui.chip(activity, chipText, Ui.accent(activity), Ui.accentSoft(activity));
        Ui.clickable(ref, v -> opener.onOpenUnit(pid, pname, uid));
        parent.addView(ref, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 20, 2, 0, 2));
    }

    /** Builds a 3-dot staggered pulse indicator aligned with Session's {@code .sw-live-spark}. */
    static LinearLayout buildPulseDots(Context context, int color, int dotDp, List<Animator> sink) {
        LinearLayout dots = Ui.row(context);
        dots.setGravity(Gravity.CENTER_VERTICAL);
        int size = Ui.dp(context, dotDp);
        for (int i = 0; i < 3; i++) {
            View dot = new View(context);
            GradientDrawable gd = new GradientDrawable();
            gd.setShape(GradientDrawable.OVAL);
            gd.setColor(color);
            dot.setBackground(gd);
            dots.addView(dot, Ui.margins(context, size, size, i == 0 ? 0 : 3, 0, 0, 0));

            ObjectAnimator alpha = ObjectAnimator.ofFloat(dot, View.ALPHA, 0.28f, 1f);
            alpha.setDuration(550L);
            alpha.setStartDelay(i * 150L);
            alpha.setRepeatMode(ValueAnimator.REVERSE);
            alpha.setRepeatCount(ValueAnimator.INFINITE);

            ObjectAnimator sx = ObjectAnimator.ofFloat(dot, View.SCALE_X, 0.78f, 1.16f);
            sx.setDuration(550L);
            sx.setStartDelay(i * 150L);
            sx.setRepeatMode(ValueAnimator.REVERSE);
            sx.setRepeatCount(ValueAnimator.INFINITE);

            ObjectAnimator sy = ObjectAnimator.ofFloat(dot, View.SCALE_Y, 0.78f, 1.16f);
            sy.setDuration(550L);
            sy.setStartDelay(i * 150L);
            sy.setRepeatMode(ValueAnimator.REVERSE);
            sy.setRepeatCount(ValueAnimator.INFINITE);

            AnimatorSet set = new AnimatorSet();
            set.playTogether(alpha, sx, sy);
            set.start();
            sink.add(set);
        }
        return dots;
    }

    /** Builds Session-style sliding progress scan bar shown underneath an active running tool row. */
    static View buildRunningScanBar(
            BaseActivity activity,
            int accentColor,
            BooleanSupplier stillActive,
            List<Animator> sink) {
        FrameLayout track = new FrameLayout(activity);
        track.setClipChildren(true);
        track.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(accentColor, Ui.isDark(activity) ? 36 : 24),
                0, activity, 999));
        View bar = new View(activity);
        bar.setBackground(Ui.rounded(accentColor, 0, activity, 999));
        int barW = Ui.dp(activity, 64);
        track.addView(bar, new FrameLayout.LayoutParams(barW, Ui.MATCH));
        track.post(() -> {
            int trackW = track.getWidth();
            if (trackW <= 0 || !stillActive.getAsBoolean()
                    || activity.isFinishing() || activity.isDestroyed()) {
                return;
            }
            ObjectAnimator slide = ObjectAnimator.ofFloat(bar, View.TRANSLATION_X, -barW, trackW);
            slide.setDuration(1150L);
            slide.setRepeatCount(ValueAnimator.INFINITE);
            slide.setInterpolator(new LinearInterpolator());
            slide.start();
            sink.add(slide);
        });
        return track;
    }
}
