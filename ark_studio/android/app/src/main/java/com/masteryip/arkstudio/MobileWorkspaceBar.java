package com.masteryip.arkstudio;

import android.content.Intent;
import android.view.Gravity;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Ui;

/** Native equivalents of the Web phone's MOBILE_PRIMARY_TABS. */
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
        setBackgroundColor(Ui.bg(a));
        setPadding(Ui.dp(a, 2), Ui.dp(a, 3), Ui.dp(a, 2), Ui.dp(a, 3));
        for (Workspace item : Workspace.values()) {
            LinearLayout tab = Ui.column(a);
            tab.setGravity(Gravity.CENTER);
            tab.setMinimumHeight(Ui.dp(a, 52));
            ImageView icon = new ImageView(a);
            icon.setImageResource(item.icon);
            tab.addView(icon, Ui.lp(Ui.dp(a, 21), Ui.dp(a, 21)));
            TextView label = Ui.oneLine(Ui.label(a, a.getString(item.label), 9.5f, Ui.muted(a), true));
            label.setGravity(Gravity.CENTER);
            label.setPadding(0, Ui.dp(a, 3), 0, 0);
            tab.addView(label, Ui.lp(Ui.MATCH, Ui.WRAP));
            tab.setContentDescription(a.getString(item.label));
            tab.setBackground(Ui.rounded(Ui.bg(a), 0, a, 8));
            Ui.clickable(tab, v -> { if (!tab.isSelected()) open(a, item); });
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
            ((ImageView) tab.getChildAt(0)).setColorFilter(color);
            ((TextView) tab.getChildAt(1)).setTextColor(color);
        }
    }

    private static void open(BaseActivity a, Workspace item) {
        Intent intent;
        switch (item) {
            case RESEARCH: intent = NodeBrowserActivity.intent(a, WebRoutes.IDEAS); break;
            case MAP: intent = NodeBrowserActivity.intent(a, WebRoutes.MAP); break;
            case ASSISTANT: intent = new Intent(a, AssistantActivity.class); break;
            default:
                int tab = item == Workspace.HOME ? ShellActivity.TAB_HOME
                        : item == Workspace.SETTINGS ? ShellActivity.TAB_MORE : ShellActivity.TAB_TASKS;
                if (a instanceof ShellActivity) {
                    ((ShellActivity) a).select(tab);
                    return;
                }
                intent = ShellActivity.intent(a, tab);
        }
        a.startActivity(intent);
        if (!(a instanceof ShellActivity)) a.finish();
    }
}
