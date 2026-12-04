package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.platform.Accounts;

import java.util.Locale;

/**
 * Persistence and strict tab-isolation helpers for Dual Mode ({@code "simple"} / {@code "full"}),
 * scoped per normalized server/user with synchronous {@code commit()} on writes so mode switches
 * never bleed across activities (T-0273).
 */
public final class UiModeStore {
    public static final String MODE_SIMPLE = "simple";
    public static final String MODE_FULL = "full";
    public static final String LAYOUT_WATERFALL = "waterfall";
    public static final String LAYOUT_ZHIHU = "zhihu";

    private static final String PREFS = "ark_ui_mode";
    private static final String KEY_MODE = "ui_mode";
    private static final String KEY_LAYOUT = "simple_feed_layout";
    private static final String KEY_CHOSEN = "ui_mode_chosen";

    private UiModeStore() {}

    /** Normalized scope key shared consistently across MainActivity, ShellActivity and Settings. */
    public static String scopePrefix(String serverUrl, String user) {
        String rawServer = serverUrl == null ? "" : serverUrl.trim();
        String normServer = rawServer.isEmpty() ? "" : ArkClient.normalizeBase(rawServer).toLowerCase(Locale.ROOT);
        String normUser = user == null ? "" : user.trim().toLowerCase(Locale.ROOT);
        if (normServer.isEmpty() && normUser.isEmpty()) return "";
        return normServer + "|" + normUser + "|";
    }

    static String scopePrefix(AccountSession session) {
        if (session == null) return "";
        return scopePrefix(session.serverUrl, session.user);
    }

    /**
     * Maps any incoming {@link ShellActivity} tab index into a valid tab for the active mode so
     * Full Mode tab indices can never leak into Simple Mode or vice versa.
     */
    public static int mapTabForMode(int tab, boolean simpleMode) {
        if (simpleMode) {
            switch (tab) {
                case ShellActivity.SIMPLE_TAB_FEED:
                    return ShellActivity.SIMPLE_TAB_FEED;
                case ShellActivity.SIMPLE_TAB_REVIEW:
                    return ShellActivity.SIMPLE_TAB_REVIEW;
                case ShellActivity.SIMPLE_TAB_SESSIONS:
                    return ShellActivity.SIMPLE_TAB_SESSIONS;
                case ShellActivity.SIMPLE_TAB_ME:
                case ShellActivity.TAB_MORE:
                    return ShellActivity.SIMPLE_TAB_ME;
                default:
                    return ShellActivity.SIMPLE_TAB_FEED;
            }
        }
        if (tab >= ShellActivity.TAB_HOME && tab <= ShellActivity.TAB_MORE) {
            return tab;
        }
        return ShellActivity.TAB_HOME;
    }

    private static AccountSession resolveSession(Context c) {
        if (c == null) return null;
        try {
            return Accounts.active(c);
        } catch (RuntimeException ignored) {
            return null;
        }
    }

    private static SharedPreferences prefs(Context c) {
        return c.getApplicationContext().getSharedPreferences(PREFS, 0);
    }

    public static String getUiMode(Context c) {
        return getUiMode(c, resolveSession(c));
    }

    public static String getUiMode(Context c, AccountSession session) {
        if (c == null) return MODE_FULL;
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        String val = prefix.isEmpty() ? null : p.getString(prefix + KEY_MODE, null);
        if (val == null) val = p.getString(KEY_MODE, MODE_FULL);
        return MODE_SIMPLE.equals(val) ? MODE_SIMPLE : MODE_FULL;
    }

    public static boolean isSimpleMode(Context c) {
        return MODE_SIMPLE.equals(getUiMode(c));
    }

    public static boolean isSimpleMode(Context c, AccountSession session) {
        return MODE_SIMPLE.equals(getUiMode(c, session));
    }

    public static void setSimpleMode(Context c, boolean simple) {
        setSimpleMode(c, resolveSession(c), simple);
    }

    public static void setSimpleMode(Context c, AccountSession session, boolean simple) {
        if (c == null) return;
        String mode = simple ? MODE_SIMPLE : MODE_FULL;
        String prefix = scopePrefix(session);
        SharedPreferences.Editor ed = prefs(c).edit();
        ed.putString(KEY_MODE, mode).putBoolean(KEY_CHOSEN, true);
        if (!prefix.isEmpty()) {
            ed.putString(prefix + KEY_MODE, mode).putBoolean(prefix + KEY_CHOSEN, true);
        }
        // Synchronous commit guarantees new ShellActivity reads the updated mode immediately.
        ed.commit();
    }

    public static String getFeedLayout(Context c) {
        return getFeedLayout(c, resolveSession(c));
    }

    public static String getFeedLayout(Context c, AccountSession session) {
        if (c == null) return LAYOUT_ZHIHU;
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        String val = prefix.isEmpty() ? null : p.getString(prefix + KEY_LAYOUT, null);
        if (val == null) val = p.getString(KEY_LAYOUT, LAYOUT_ZHIHU);
        return LAYOUT_WATERFALL.equals(val) ? LAYOUT_WATERFALL : LAYOUT_ZHIHU;
    }

    public static void setFeedLayout(Context c, String layout) {
        setFeedLayout(c, resolveSession(c), layout);
    }

    public static void setFeedLayout(Context c, AccountSession session, String layout) {
        if (c == null) return;
        String normalized = LAYOUT_WATERFALL.equals(layout) ? LAYOUT_WATERFALL : LAYOUT_ZHIHU;
        String prefix = scopePrefix(session);
        SharedPreferences.Editor ed = prefs(c).edit().putString(KEY_LAYOUT, normalized);
        if (!prefix.isEmpty()) ed.putString(prefix + KEY_LAYOUT, normalized);
        ed.commit();
    }

    public static boolean hasChosenUiMode(Context c) {
        return hasChosenUiMode(c, resolveSession(c));
    }

    public static boolean hasChosenUiMode(Context c, AccountSession session) {
        if (c == null) return false;
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        if (!prefix.isEmpty() && p.contains(prefix + KEY_CHOSEN)) {
            return p.getBoolean(prefix + KEY_CHOSEN, false);
        }
        return p.getBoolean(KEY_CHOSEN, false);
    }

    public static void markUiModeChosen(Context c) {
        markUiModeChosen(c, resolveSession(c));
    }

    public static void markUiModeChosen(Context c, AccountSession session) {
        if (c == null) return;
        String prefix = scopePrefix(session);
        SharedPreferences.Editor ed = prefs(c).edit().putBoolean(KEY_CHOSEN, true);
        if (!prefix.isEmpty()) ed.putBoolean(prefix + KEY_CHOSEN, true);
        ed.commit();
    }

    /**
     * Synchronously persists the mode switch, clears the entire task back stack so zero activities
     * from the previous mode can survive, and starts a fresh {@link ShellActivity}.
     */
    public static void applyModeChange(BaseActivity a, boolean simple) {
        if (a == null) return;
        setSimpleMode(a, a.session, simple);
        a.toast(a.getString(simple ? R.string.ui_mode_switched_simple : R.string.ui_mode_switched_full));
        int startTab = simple ? ShellActivity.SIMPLE_TAB_FEED : ShellActivity.TAB_HOME;
        Intent relaunch = ShellActivity.intent(a, startTab)
                .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        a.startActivity(relaunch);
        a.finishAffinity();
    }
}
