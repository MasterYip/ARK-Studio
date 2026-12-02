package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.view.Gravity;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Ui;

/** Native equivalents of the Web phone's MOBILE_PRIMARY_TABS with crisp active pill indicator. */
final class MobileWorkspaceBar extends LinearLayout {
    enum Workspace {
        HOME(R.string.nav_home, R.drawable.ic_web_home),
        RESEARCH(R.string.shell_research, R.drawable.ic_web_bulb),
        MAP(R.string.shell_map, R.drawable.ic_web_map),
        EXECUTE(R.string.shell_execute, R.drawable.ic_web_play),
        ASSISTANT(R.string.web_assistant, R.drawable.ic_web_message),
        SETTINGS(R.string.web_settings, R.drawable.ic_web_settings);

        final int label, icon;
        Workspace(int label, int icon) {
            this.label = label;
            this.icon = icon;
        }
    }

    MobileWorkspaceBar(BaseActivity a, Workspace current) {
        super(a);
        setOrientation(HORIZONTAL);
        setGravity(Gravity.CENTER_VERTICAL);
        setBackgroundColor(Ui.cardColor(a));
        setPadding(Ui.dp(a, 2), Ui.dp(a, 4), Ui.dp(a, 2), Ui.dp(a, 4));
        for (Workspace item : Workspace.values()) {
            LinearLayout tab = Ui.column(a);
            tab.setGravity(Gravity.CENTER);
            tab.setMinimumHeight(Ui.dp(a, 50));
            FrameLayout pill = new FrameLayout(a);
            ImageView icon = new ImageView(a);
            icon.setImageResource(item.icon);
            FrameLayout.LayoutParams iconLp = new FrameLayout.LayoutParams(Ui.dp(a, 19), Ui.dp(a, 19), Gravity.CENTER);
            pill.addView(icon, iconLp);
            tab.addView(pill, Ui.lp(Ui.dp(a, 44), Ui.dp(a, 26)));
            TextView label = Ui.oneLine(Ui.mediumLabel(a, a.getString(item.label), 9.5f, Ui.muted(a)));
            label.setGravity(Gravity.CENTER);
            label.setPadding(0, Ui.dp(a, 2), 0, 0);
            tab.addView(label, Ui.lp(Ui.MATCH, Ui.WRAP));
            tab.setContentDescription(a.getString(item.label));
            tab.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 10));
            Ui.clickable(tab, v -> {
                if (tab.isSelected() && !a.reopenActiveWorkspace()) return;
                a.leaveWorkspace(() -> open(a, item));
            });
            addView(tab, Ui.lp(0, Ui.WRAP, 1));
        }
        select(current);
    }

    void select(Workspace current) {
        for (Workspace item : Workspace.values()) {
            LinearLayout tab = (LinearLayout) getChildAt(item.ordinal());
            boolean active = item == current;
            int color = active ? Ui.color(getContext(), R.color.ark_link) : Ui.muted(getContext());
            tab.setSelected(active);
            FrameLayout pill = (FrameLayout) tab.getChildAt(0);
            pill.setBackground(active ? Ui.rounded(Ui.accentSoft(getContext()), 0, getContext(), 999) : null);
            ((ImageView) pill.getChildAt(0)).setColorFilter(color);
            TextView label = (TextView) tab.getChildAt(1);
            label.setTextColor(color);
            label.setTypeface(active ? Ui.bold(getContext()) : Ui.medium(getContext()));
        }
    }

    private static void open(BaseActivity a, Workspace item) {
        Intent intent;
        switch (item) {
            case RESEARCH: intent = ResearchActivity.intent(a, "#/research/ideas"); break;
            case MAP: intent = WorkspaceMapActivity.open(a); break;
            case SETTINGS: intent = WorkspaceSettingsActivity.intent(a, WebRoutes.SETTINGS); break;
            case ASSISTANT: intent = new Intent(a, AssistantActivity.class); break;
            default:
                int tab = item == Workspace.HOME ? ShellActivity.TAB_HOME : ShellActivity.TAB_RUNS;
                if (a instanceof ShellActivity) {
                    ((ShellActivity) a).select(tab);
                    return;
                }
                intent = ShellActivity.workspaceTab(a, tab);
        }
        intent.addFlags(Intent.FLAG_ACTIVITY_NO_ANIMATION);
        a.startActivity(intent);
        a.overridePendingTransition(0, 0);
        if (!(a instanceof ShellActivity) && !(a instanceof WorkspaceMapActivity)) {
            a.finish();
            a.overridePendingTransition(0, 0);
        }
    }
}
