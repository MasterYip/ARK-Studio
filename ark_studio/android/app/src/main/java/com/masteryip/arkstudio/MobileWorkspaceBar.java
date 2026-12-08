/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.function.IntConsumer;

/** Native equivalents of the Web phone's MOBILE_PRIMARY_TABS with crisp active pill indicator. */
final class MobileWorkspaceBar extends LinearLayout {
    private TextView homeBadge;
    private TextView executeBadge;
    private View assistantDot;
    private View simpleSessionsDot;
    private View meUpdateDot;
    private boolean simpleMode;
    private final LinearLayout[] simpleTabs = new LinearLayout[4];
    private FrameLayout simpleMeAvatarRing;
    private UserAvatar simpleMeAvatar;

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
        setClipChildren(false);
        setClipToPadding(false);
        setBackgroundColor(Ui.cardColor(a));
        setPadding(Ui.dp(a, 2), Ui.dp(a, 4), Ui.dp(a, 2), Ui.dp(a, 4));
        for (Workspace item : Workspace.values()) {
            LinearLayout tab = Ui.column(a);
            tab.setGravity(Gravity.CENTER);
            tab.setClipChildren(false);
            tab.setClipToPadding(false);
            tab.setMinimumHeight(Ui.dp(a, 50));
            FrameLayout pill = new FrameLayout(a);
            pill.setClipChildren(false);
            pill.setClipToPadding(false);
            ImageView icon = new ImageView(a);
            icon.setImageResource(item.icon);
            FrameLayout.LayoutParams iconLp = new FrameLayout.LayoutParams(Ui.dp(a, 19), Ui.dp(a, 19), Gravity.CENTER);
            pill.addView(icon, iconLp);
            if (item == Workspace.HOME || item == Workspace.EXECUTE) {
                TextView badge = Ui.badgePill(a);
                FrameLayout.LayoutParams badgeLp = new FrameLayout.LayoutParams(
                        Ui.WRAP, Ui.dp(a, 15), Gravity.TOP | Gravity.END);
                badgeLp.setMargins(0, -Ui.dp(a, 2), -Ui.dp(a, 2), 0);
                pill.addView(badge, badgeLp);
                if (item == Workspace.HOME) homeBadge = badge;
                else executeBadge = badge;
            } else if (item == Workspace.ASSISTANT) {
                View dot = buildStatusDot(a, Ui.cardColor(a));
                FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                        Ui.dp(a, 9), Ui.dp(a, 9), Gravity.TOP | Gravity.END);
                dotLp.setMargins(0, Ui.dp(a, 1), Ui.dp(a, 8), 0);
                pill.addView(dot, dotLp);
                assistantDot = dot;
            }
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

    /**
     * Simple Mode 4+1 bottom navigation bar (T-0273):
     * {@code 首页 (Feed) · 地图 (Map) · [+] · 消息 (Sessions) · 我的 (Me)}.
     * No Dashboard/Board tab on the bottom bar — boards live inside 「我的」.
     */
    static MobileWorkspaceBar simpleBar(BaseActivity a, int currentTab,
                                        IntConsumer onSelect, Runnable onQuickAdd) {
        return new MobileWorkspaceBar(a, currentTab, onSelect, onQuickAdd);
    }

    private MobileWorkspaceBar(BaseActivity a, int currentTab,
                               IntConsumer onSelect, Runnable onQuickAdd) {
        super(a);
        this.simpleMode = true;
        setOrientation(HORIZONTAL);
        setGravity(Gravity.CENTER_VERTICAL);
        setClipChildren(false);
        setClipToPadding(false);
        setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        setPadding(Ui.dp(a, 4), Ui.dp(a, 5), Ui.dp(a, 4), Ui.dp(a, 5));

        addSimpleTab(a, ShellActivity.SIMPLE_TAB_FEED, R.string.simple_nav_feed,
                R.drawable.ic_web_home, true, false, false, onSelect);
        addSimpleTab(a, ShellActivity.SIMPLE_TAB_MAP, R.string.simple_nav_map,
                R.drawable.ic_web_map, false, false, false, onSelect);
        addCenterQuickAddButton(a, onQuickAdd);
        addSimpleTab(a, ShellActivity.SIMPLE_TAB_SESSIONS, R.string.simple_nav_sessions,
                R.drawable.ic_web_message, false, true, false, onSelect);
        addSimpleTab(a, ShellActivity.SIMPLE_TAB_ME, R.string.simple_nav_me,
                R.drawable.ic_web_user, false, false, true, onSelect);

        selectSimpleTab(currentTab);
    }

    private void addSimpleTab(BaseActivity a, int tabIndex, int labelRes, int iconRes,
                              boolean attachNeedsBadge, boolean attachSessionBadge,
                              boolean useProfileAvatar, IntConsumer onSelect) {
        LinearLayout tab = Ui.column(a);
        tab.setGravity(Gravity.CENTER);
        tab.setClipChildren(false);
        tab.setClipToPadding(false);
        tab.setMinimumHeight(Ui.dp(a, 52));

        FrameLayout pill = new FrameLayout(a);
        pill.setClipChildren(false);
        pill.setClipToPadding(false);
        if (useProfileAvatar) {
            simpleMeAvatarRing = new FrameLayout(a);
            simpleMeAvatarRing.setPadding(Ui.dp(a, 1.5f), Ui.dp(a, 1.5f), Ui.dp(a, 1.5f), Ui.dp(a, 1.5f));
            String userLabel = a.session == null ? "Me" : MainActivity.displayUser(a.session);
            simpleMeAvatar = new UserAvatar(a, userLabel, 21);
            JSONObject cachedProfile = SimpleFeedCache.peekMeProfileFast(a.session);
            if (cachedProfile != null) {
                simpleMeAvatar.bind(userLabel, cachedProfile);
            }
            simpleMeAvatarRing.addView(simpleMeAvatar, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER));
            pill.addView(simpleMeAvatarRing, new FrameLayout.LayoutParams(Ui.dp(a, 24), Ui.dp(a, 24), Gravity.CENTER));

            View dot = new View(a);
            android.graphics.drawable.GradientDrawable dotBg = new android.graphics.drawable.GradientDrawable();
            dotBg.setShape(android.graphics.drawable.GradientDrawable.OVAL);
            dotBg.setColor(Ui.primaryBtn(a));
            dotBg.setStroke(Ui.dp(a, 1.5f), ZhihuReviewCardView.zhihuChrome(a));
            dot.setBackground(dotBg);
            dot.setVisibility(View.GONE);
            FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                    Ui.dp(a, 8), Ui.dp(a, 8), Gravity.TOP | Gravity.END);
            dotLp.setMargins(0, 0, Ui.dp(a, 7), 0);
            pill.addView(dot, dotLp);
            meUpdateDot = dot;
        } else {
            ImageView icon = new ImageView(a);
            icon.setImageResource(iconRes);
            pill.addView(icon, new FrameLayout.LayoutParams(Ui.dp(a, 21), Ui.dp(a, 21), Gravity.CENTER));
        }
        if (attachNeedsBadge || attachSessionBadge) {
            TextView badge = Ui.badgePill(a);
            FrameLayout.LayoutParams badgeLp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.dp(a, 15), Gravity.TOP | Gravity.END);
            badgeLp.setMargins(0, -Ui.dp(a, 2), -Ui.dp(a, 2), 0);
            pill.addView(badge, badgeLp);
            if (attachNeedsBadge) homeBadge = badge;
            if (attachSessionBadge) {
                executeBadge = badge;
                View dot = buildStatusDot(a, ZhihuReviewCardView.zhihuChrome(a));
                FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                        Ui.dp(a, 9), Ui.dp(a, 9), Gravity.TOP | Gravity.END);
                dotLp.setMargins(0, 0, Ui.dp(a, 8), 0);
                pill.addView(dot, dotLp);
                simpleSessionsDot = dot;
            }
        }
        tab.addView(pill, Ui.lp(Ui.dp(a, 46), Ui.dp(a, 26)));

        TextView label = Ui.oneLine(Ui.mediumLabel(a, a.getString(labelRes), 10f, ZhihuReviewCardView.zhihuMuted(a)));
        label.setGravity(Gravity.CENTER);
        label.setPadding(0, Ui.dp(a, 2), 0, 0);
        tab.addView(label, Ui.lp(Ui.MATCH, Ui.WRAP));
        tab.setContentDescription(a.getString(labelRes));
        tab.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 10));
        Ui.clickable(tab, v -> {
            if (onSelect != null) onSelect.accept(tabIndex);
        });
        simpleTabs[tabIndex] = tab;
        addView(tab, Ui.lp(0, Ui.WRAP, 1));
    }

    private void addCenterQuickAddButton(BaseActivity a, Runnable onQuickAdd) {
        FrameLayout holder = new FrameLayout(a);
        holder.setClipChildren(false);
        holder.setClipToPadding(false);
        holder.setMinimumHeight(Ui.dp(a, 52));

        // ARK logo blue 40dp circular "+" button
        FrameLayout fab = new FrameLayout(a);
        android.graphics.drawable.GradientDrawable circle = new android.graphics.drawable.GradientDrawable();
        circle.setShape(android.graphics.drawable.GradientDrawable.OVAL);
        circle.setColor(Ui.primaryBtn(a));
        fab.setBackground(circle);
        fab.setElevation(Ui.dp(a, 3));
        fab.setContentDescription(a.getString(R.string.simple_nav_add));
        fab.setTooltipText(a.getString(R.string.simple_nav_add));

        ImageView plus = new ImageView(a);
        plus.setImageResource(R.drawable.ic_web_plus);
        plus.setColorFilter(Color.WHITE);
        fab.addView(plus, new FrameLayout.LayoutParams(Ui.dp(a, 20), Ui.dp(a, 20), Gravity.CENTER));
        Ui.clickable(fab, v -> {
            if (onQuickAdd != null) onQuickAdd.run();
        });

        holder.addView(fab, new FrameLayout.LayoutParams(Ui.dp(a, 40), Ui.dp(a, 40), Gravity.CENTER));
        addView(holder, Ui.lp(0, Ui.WRAP, 1));
    }

    void bindProfileAvatar(String userLabel, JSONObject profile) {
        if (simpleMeAvatar != null && userLabel != null) {
            simpleMeAvatar.bind(userLabel, profile);
        }
    }

    void selectSimpleTab(int tabIndex) {
        if (!simpleMode) return;
        for (int i = 0; i < simpleTabs.length; i++) {
            LinearLayout tab = simpleTabs[i];
            if (tab == null) continue;
            boolean active = i == tabIndex;
            int color = active ? ZhihuReviewCardView.zhihuBlue(getContext()) : ZhihuReviewCardView.zhihuMuted(getContext());
            tab.setSelected(active);
            FrameLayout pill = (FrameLayout) tab.getChildAt(0);
            View primary = pill.getChildAt(0);
            if (primary instanceof ImageView) {
                pill.setBackground(active ? Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(getContext()), 0, getContext(), 999) : null);
                ((ImageView) primary).setColorFilter(color);
            } else if (simpleMeAvatarRing != null) {
                android.graphics.drawable.GradientDrawable ring = new android.graphics.drawable.GradientDrawable();
                ring.setShape(android.graphics.drawable.GradientDrawable.OVAL);
                ring.setColor(Color.TRANSPARENT);
                if (active) ring.setStroke(Ui.dp(getContext(), 1.8f), color);
                simpleMeAvatarRing.setBackground(ring);
            }
            TextView label = (TextView) tab.getChildAt(1);
            label.setTextColor(color);
            label.setTypeface(active ? Ui.bold(getContext()) : Ui.medium(getContext()));
        }
    }

    /** Updates bottom-bar count pills synced with Desktop Semantic Color System (unread orange, seen slate, error red). */
    void updateBadges(UnreadBadges.NeedsBadge needs, UnreadBadges.SessionBadge sessions) {
        updateBadges(needs, sessions, null);
    }

    /** Updates bottom-bar count pills and ARK Assistant unread/error dots (T-0441). */
    void updateBadges(
            UnreadBadges.NeedsBadge needs,
            UnreadBadges.SessionBadge sessions,
            UnreadBadges.AssistantBadge assistant) {
        Context c = getContext();
        int unreadBg = Ui.semUnreadSolid(c);
        int onUnread = Ui.semOnUnread(c);
        int seenBg = Ui.semSeenBg(c);
        int seenFg = Ui.semSeen(c);
        if (homeBadge != null) {
            if (needs == null || needs.state == UnreadBadges.NeedsBadge.State.NONE) {
                Ui.styleBadgePill(homeBadge, "", 0, onUnread);
            } else if (needs.state == UnreadBadges.NeedsBadge.State.NEW) {
                Ui.styleBadgePill(homeBadge, needs.label, unreadBg, onUnread);
            } else {
                Ui.styleBadgePill(homeBadge, needs.label, seenBg, seenFg);
            }
        }
        boolean hasSessionPill = sessions != null && sessions.state != UnreadBadges.SessionBadge.State.NONE;
        if (executeBadge != null) {
            if (!hasSessionPill) {
                Ui.styleBadgePill(executeBadge, "", 0, onUnread);
            } else if (!simpleMode && sessions.state == UnreadBadges.SessionBadge.State.ERROR) {
                Ui.styleBadgePill(executeBadge, sessions.label, Ui.semErrorSolid(c), Ui.semOnError(c));
            } else {
                // Simple Mode Messages tab badge always uses the unified unread color (--sem-unread-solid: #C25400).
                Ui.styleBadgePill(executeBadge, sessions.label, unreadBg, onUnread);
            }
        }
        if (assistantDot != null) {
            applyStatusDot(c, assistantDot, assistant, Ui.cardColor(c));
        }
        if (simpleSessionsDot != null) {
            if (!hasSessionPill && assistant != null && assistant.hasDot()) {
                applyStatusDot(c, simpleSessionsDot, assistant, ZhihuReviewCardView.zhihuChrome(c));
            } else {
                simpleSessionsDot.setVisibility(View.GONE);
            }
        }
    }

    private static View buildStatusDot(Context c, int strokeColor) {
        View dot = new View(c);
        android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
        bg.setShape(android.graphics.drawable.GradientDrawable.OVAL);
        bg.setColor(Ui.semUnreadSolid(c));
        bg.setStroke(Ui.dp(c, 1.5f), strokeColor);
        dot.setBackground(bg);
        dot.setVisibility(View.GONE);
        return dot;
    }

    private static void applyStatusDot(
            Context c, View dot, UnreadBadges.AssistantBadge badge, int strokeColor) {
        if (badge == null || !badge.hasDot()) {
            dot.setVisibility(View.GONE);
            return;
        }
        android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
        bg.setShape(android.graphics.drawable.GradientDrawable.OVAL);
        bg.setColor(badge.isError() ? Ui.semErrorSolid(c) : Ui.semUnreadSolid(c));
        bg.setStroke(Ui.dp(c, 1.5f), strokeColor);
        dot.setBackground(bg);
        dot.setContentDescription(c.getString(
                badge.isError() ? R.string.assistant_badge_error : R.string.assistant_badge_unread));
        dot.setVisibility(View.VISIBLE);
    }

    /** Shows or hides the subtle ARK-blue update indicator dot on the Me tab. */
    void setUpdateAvailable(boolean available) {
        if (meUpdateDot != null) {
            meUpdateDot.setVisibility(available ? View.VISIBLE : View.GONE);
        }
    }

    void select(Workspace current) {
        if (simpleMode) return;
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
