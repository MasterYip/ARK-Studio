/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.MapScopeFoldState;
import com.masteryip.arkstudio.model.NodeMarkers;
import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;

import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * Persistence and strict tab-isolation helpers for Dual Mode ({@code "simple"} / {@code "full"}),
 * scoped per normalized server/user with synchronous {@code commit()} on writes so mode switches
 * never bleed across activities (T-0273).
 */
public final class UiModeStore {
    public static final String MODE_SIMPLE = "simple";
    public static final String MODE_FULL = "full";
    public static final int EXPERIENCE_DEFAULT = 0;
    public static final int EXPERIENCE_ADVANCED = 1;
    public static final int EXPERIENCE_WEB = 2;
    public static final String LAYOUT_WATERFALL = "waterfall";
    public static final String LAYOUT_ZHIHU = "zhihu";
    public static final String FEED_SCOPE_PENDING = SimpleFeedModel.FEED_SCOPE_PENDING;
    public static final String FEED_SCOPE_UNREAD = SimpleFeedModel.FEED_SCOPE_UNREAD;
    public static final String FEED_SCOPE_ALL = SimpleFeedModel.FEED_SCOPE_ALL;
    public static final String HIDDEN_SENTINEL_NONE = "__none__";

    /** Device-local font size presets (never synced to desktop). */
    public static final int FONT_SIZE_COMPACT = 0;
    public static final int FONT_SIZE_SMALL = 1;
    public static final int FONT_SIZE_NORMAL = 2;
    public static final int FONT_SIZE_LARGE = 3;

    private static final String PREFS = "ark_ui_mode";
    private static final String KEY_MODE = "ui_mode";
    private static final String KEY_BOARD_ALL_PROJECTS = "board_all_projects";
    private static final String KEY_FEED_ASSIGNEES = "feed_assignees";
    private static final String KEY_LAYOUT = "simple_feed_layout";
    private static final String KEY_FEED_SCOPE = "simple_feed_scope";
    private static final String KEY_FONT_SIZE = "local_font_size";
    private static final String KEY_CONTENT_SORT_LATEST = "content_sort_latest";
    private static final String KEY_CHOSEN = "ui_mode_chosen";
    private static final String KEY_FEED_HIDDEN_PROJECTS = "feed_hidden_projects";
    private static final String KEY_MAP_SCOPE_FOLD = "map_scope_fold";
    private static final String KEY_CUSTOM_BOOKMARK_FOLDERS = "custom_bookmark_folders";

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
                case ShellActivity.SIMPLE_TAB_MAP:
                    return ShellActivity.SIMPLE_TAB_MAP;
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

    /** Normalizes a persisted UI-mode preference; fresh installs default to {@link #MODE_SIMPLE} (default edition). */
    public static String normalizeUiMode(String mode) {
        return MODE_FULL.equals(mode) ? MODE_FULL : MODE_SIMPLE;
    }

    /** Resolves the unified experience mode from persisted appMode and uiMode preferences. */
    public static int resolveExperienceMode(String appMode, String uiMode) {
        if (Accounts.MODE_WEB.equals(Accounts.normalizeAppMode(appMode))) return EXPERIENCE_WEB;
        return MODE_SIMPLE.equals(normalizeUiMode(uiMode)) ? EXPERIENCE_DEFAULT : EXPERIENCE_ADVANCED;
    }

    public static String getUiMode(Context c) {
        return getUiMode(c, resolveSession(c));
    }

    public static String getUiMode(Context c, AccountSession session) {
        if (c == null) return MODE_SIMPLE;
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        String val = prefix.isEmpty() ? null : p.getString(prefix + KEY_MODE, null);
        if (val == null) val = p.getString(KEY_MODE, MODE_SIMPLE);
        return normalizeUiMode(val);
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
        ed.apply();
    }

    /** Device-local Home feed content scope: {@code pending} (default) / {@code unread} / {@code all}. */
    public static String getFeedScope(Context c, AccountSession session) {
        if (c == null) return FEED_SCOPE_PENDING;
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        String val = prefix.isEmpty() ? null : p.getString(prefix + KEY_FEED_SCOPE, null);
        if (val == null) val = p.getString(KEY_FEED_SCOPE, FEED_SCOPE_PENDING);
        if (FEED_SCOPE_UNREAD.equals(val)) return FEED_SCOPE_UNREAD;
        if (FEED_SCOPE_ALL.equals(val)) return FEED_SCOPE_ALL;
        return FEED_SCOPE_PENDING;
    }

    public static void setFeedScope(Context c, AccountSession session, String scope) {
        if (c == null) return;
        String clean = FEED_SCOPE_UNREAD.equals(scope) ? FEED_SCOPE_UNREAD
                : FEED_SCOPE_ALL.equals(scope) ? FEED_SCOPE_ALL
                : FEED_SCOPE_PENDING;
        String prefix = scopePrefix(session);
        SharedPreferences.Editor ed = prefs(c).edit().putString(KEY_FEED_SCOPE, clean);
        if (!prefix.isEmpty()) ed.putString(prefix + KEY_FEED_SCOPE, clean);
        ed.apply();
    }

    /** Device-local font size preset ({@link #FONT_SIZE_COMPACT}..{@link #FONT_SIZE_LARGE}). */
    public static int getFontSize(Context c) {
        if (c == null) return FONT_SIZE_NORMAL;
        int raw = prefs(c).getInt(KEY_FONT_SIZE, FONT_SIZE_NORMAL);
        if (raw < FONT_SIZE_COMPACT || raw > FONT_SIZE_LARGE) return FONT_SIZE_NORMAL;
        return raw;
    }

    public static void setFontSize(Context c, int level) {
        if (c == null) return;
        int clean = Math.max(FONT_SIZE_COMPACT, Math.min(FONT_SIZE_LARGE, level));
        prefs(c).edit().putInt(KEY_FONT_SIZE, clean).apply();
    }

    /** Global device-local sort mode ({@code 默认 / 最新}) shared across comments and attachments everywhere. */
    public static SimpleCommentModel.SortMode getContentSortMode(Context c) {
        if (c == null) return SimpleCommentModel.SortMode.DEFAULT;
        boolean latest = prefs(c).getBoolean(KEY_CONTENT_SORT_LATEST, false);
        return latest ? SimpleCommentModel.SortMode.LATEST : SimpleCommentModel.SortMode.DEFAULT;
    }

    public static void setContentSortMode(Context c, SimpleCommentModel.SortMode mode) {
        if (c == null) return;
        boolean latest = mode == SimpleCommentModel.SortMode.LATEST;
        prefs(c).edit().putBoolean(KEY_CONTENT_SORT_LATEST, latest).apply();
    }

    private static String mapFoldPrefKey(AccountSession session, String projectId, String namespace) {
        String prefix = scopePrefix(session);
        String pid = projectId == null ? "" : projectId.trim();
        if (pid.isEmpty() && session != null && session.projectId != null) {
            pid = session.projectId.trim();
        }
        String ns = (namespace == null || namespace.trim().isEmpty()) ? "simple" : namespace.trim();
        return prefix + KEY_MAP_SCOPE_FOLD + "|" + ns + "|" + pid;
    }

    /** Loads persisted Map / Topic explorer folded keys (defaulting to collapsed on first visit). */
    public static Set<String> loadMapScopeClosed(
            Context c, AccountSession session, String projectId, String namespace,
            java.util.Collection<String> defaults) {
        if (c == null) return MapScopeFoldState.decode(null, defaults);
        String raw = prefs(c).getString(mapFoldPrefKey(session, projectId, namespace), null);
        return MapScopeFoldState.decode(raw, defaults);
    }

    /** Persists Map / Topic explorer folded keys per (server, user, project, explorer namespace). */
    public static void saveMapScopeClosed(
            Context c, AccountSession session, String projectId, String namespace,
            java.util.Collection<String> closed) {
        if (c == null) return;
        prefs(c).edit()
                .putString(mapFoldPrefKey(session, projectId, namespace), MapScopeFoldState.encode(closed))
                .apply();
    }

    private static String bookmarkFoldersPrefKey(AccountSession session) {
        String prefix = scopePrefix(session);
        return prefix.isEmpty() ? KEY_CUSTOM_BOOKMARK_FOLDERS : (prefix + KEY_CUSTOM_BOOKMARK_FOLDERS);
    }

    /** Loads locally persisted custom bookmark folders (MRU ordered) for the active server/user. */
    public static List<String> loadCustomBookmarkFolders(Context c, AccountSession session) {
        if (c == null) return new java.util.ArrayList<>();
        return NodeMarkers.decodeFolderCatalog(prefs(c).getString(bookmarkFoldersPrefKey(session), ""));
    }

    /** Saves the custom bookmark folder catalog (MRU ordered) for the active server/user. */
    public static void saveCustomBookmarkFolders(Context c, AccountSession session, java.util.Collection<String> folders) {
        if (c == null) return;
        prefs(c).edit()
                .putString(bookmarkFoldersPrefKey(session), NodeMarkers.encodeFolderCatalog(folders))
                .apply();
    }

    /** Adds or bumps {@code folderName} to the front (most-recently-used) of the local folder catalog. */
    public static List<String> rememberCustomBookmarkFolder(Context c, AccountSession session, String folderName) {
        String clean = NodeMarkers.sanitizeFolderName(folderName);
        List<String> existing = loadCustomBookmarkFolders(c, session);
        if (clean.isEmpty() || clean.indexOf(':') >= 0) return existing;
        java.util.ArrayList<String> next = new java.util.ArrayList<>(existing.size() + 1);
        next.add(clean);
        for (String item : existing) {
            if (!clean.equals(item)) next.add(item);
        }
        saveCustomBookmarkFolders(c, session, next);
        return next;
    }

    /** Merges server-discovered custom bookmark folders into local storage without losing empty local folders. */
    public static List<String> mergeCustomBookmarkFolders(
            Context c, AccountSession session, java.util.Collection<String> discovered,
            List<NodeMarkers.Group> groups) {
        List<String> merged = NodeMarkers.mergeCustomFolderCatalog(
                loadCustomBookmarkFolders(c, session), discovered, groups);
        saveCustomBookmarkFolders(c, session, merged);
        return merged;
    }

    /** Removes a custom folder from the local catalog (used when user deletes an empty local folder). */
    public static List<String> removeCustomBookmarkFolder(Context c, AccountSession session, String folderName) {
        List<String> existing = loadCustomBookmarkFolders(c, session);
        if (folderName == null || folderName.trim().isEmpty()) return existing;
        String target = folderName.trim();
        java.util.ArrayList<String> next = new java.util.ArrayList<>();
        for (String item : existing) {
            if (!target.equals(item)) next.add(item);
        }
        saveCustomBookmarkFolders(c, session, next);
        return next;
    }

    public static float fontScaleForLevel(int level) {
        switch (level) {
            case FONT_SIZE_COMPACT: return 0.86f;
            case FONT_SIZE_SMALL: return 0.93f;
            case FONT_SIZE_LARGE: return 1.10f;
            case FONT_SIZE_NORMAL:
            default: return 1.00f;
        }
    }

    public static float fontScaleMultiplier(Context c) {
        return fontScaleForLevel(getFontSize(c));
    }

    /** Wraps an Activity base context with the user's device-local font scale multiplier. */
    public static Context wrapFontScale(Context base) {
        if (base == null) return null;
        float mult = fontScaleMultiplier(base);
        if (Math.abs(mult - 1.0f) < 0.005f) return base;
        android.content.res.Configuration cfg = new android.content.res.Configuration(
                base.getResources().getConfiguration());
        float sys = cfg.fontScale > 0f ? cfg.fontScale : 1.0f;
        cfg.fontScale = Math.max(0.75f, Math.min(1.50f, sys * mult));
        return base.createConfigurationContext(cfg);
    }

    public static String fontSizeLabel(Context c, int level) {
        if (c == null) return "";
        switch (level) {
            case FONT_SIZE_COMPACT: return c.getString(R.string.font_size_compact);
            case FONT_SIZE_SMALL: return c.getString(R.string.font_size_small);
            case FONT_SIZE_LARGE: return c.getString(R.string.font_size_large);
            case FONT_SIZE_NORMAL:
            default: return c.getString(R.string.font_size_normal);
        }
    }

    /** Presents a modern ActionSheet to pick device-local font size and recreates the Activity smoothly. */
    public static void showFontSizePicker(android.app.Activity activity) {
        if (activity == null || activity.isFinishing() || activity.isDestroyed()) return;
        int current = getFontSize(activity);
        int[] levels = {FONT_SIZE_COMPACT, FONT_SIZE_SMALL, FONT_SIZE_NORMAL, FONT_SIZE_LARGE};
        String[] scales = {"86%", "93%", "100%", "110%"};
        com.masteryip.arkstudio.ui.ActionSheet.Builder sheet = com.masteryip.arkstudio.ui.ActionSheet.with(activity)
                .title(activity.getString(R.string.font_size_label))
                .subtitle(activity.getString(R.string.font_size_hint));
        for (int i = 0; i < levels.length; i++) {
            final int lvl = levels[i];
            String label = fontSizeLabel(activity, lvl) + "  (" + scales[i] + ")";
            sheet.add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                    "font_" + lvl, label,
                    lvl == current ? R.drawable.ic_pulse_check : 0, 0,
                    () -> {
                        if (getFontSize(activity) == lvl) return;
                        setFontSize(activity, lvl);
                        activity.recreate();
                        activity.overridePendingTransition(0, 0);
                    }));
        }
        sheet.show();
    }

    /** Unified device-local Simple Mode scope: defaults to true so Feed, Messages & Me Board aggregate ALL projects. */
    public static boolean isAllProjectsScope(Context c, AccountSession session) {
        if (c == null) return true;
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        if (!prefix.isEmpty() && p.contains(prefix + KEY_BOARD_ALL_PROJECTS)) {
            return p.getBoolean(prefix + KEY_BOARD_ALL_PROJECTS, true);
        }
        return p.getBoolean(KEY_BOARD_ALL_PROJECTS, true);
    }

    public static void setAllProjectsScope(Context c, AccountSession session, boolean allProjects) {
        if (c == null) return;
        SharedPreferences.Editor ed = prefs(c).edit();
        String prefix = scopePrefix(session);
        if (!prefix.isEmpty()) ed.putBoolean(prefix + KEY_BOARD_ALL_PROJECTS, allProjects);
        ed.putBoolean(KEY_BOARD_ALL_PROJECTS, allProjects);
        ed.commit();
    }

    public static boolean isBoardAllProjects(Context c, AccountSession session) {
        return isAllProjectsScope(c, session);
    }

    public static void setBoardAllProjects(Context c, AccountSession session, boolean allProjects) {
        setAllProjectsScope(c, session, allProjects);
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
        ed.apply();
    }

    /**
     * Returns a mutable set of project IDs hidden (unchecked) in the Simple Mode multi-project
     * Feed, scoped per {@code serverUrl|user|}. An empty set means all projects are visible.
     */
    public static Set<String> getHiddenFeedProjectIds(Context c, AccountSession session) {
        Set<String> out = new LinkedHashSet<>();
        if (c == null) return out;
        String prefix = scopePrefix(session);
        String raw = prefs(c).getString(prefix + KEY_FEED_HIDDEN_PROJECTS, "");
        if (raw == null || raw.isEmpty()) return out;
        String[] parts = raw.split("\n");
        for (String part : parts) {
            if (part == null) continue;
            String trimmed = part.trim();
            if (!trimmed.isEmpty()) out.add(trimmed);
        }
        return out;
    }

    /** Synchronously persists hidden (unchecked) Feed project IDs per {@code serverUrl|user|}. */
    public static void setHiddenFeedProjectIds(Context c, AccountSession session, Set<String> hiddenIds) {
        if (c == null) return;
        String prefix = scopePrefix(session);
        String key = prefix + KEY_FEED_HIDDEN_PROJECTS;
        StringBuilder sb = new StringBuilder();
        if (hiddenIds != null) {
            Set<String> dedup = new LinkedHashSet<>();
            for (String id : hiddenIds) {
                if (id == null) continue;
                String trimmed = id.trim();
                if (!trimmed.isEmpty()) dedup.add(trimmed);
            }
            for (String id : dedup) {
                if (sb.length() > 0) sb.append('\n');
                sb.append(id);
            }
        }
        SharedPreferences.Editor ed = prefs(c).edit();
        if (sb.length() == 0) {
            ed.remove(key);
        } else {
            ed.putString(key, sb.toString());
        }
        ed.commit();
    }

    /** Toggles a single project's visibility in the Simple Mode Feed. */
    public static void setProjectVisibleInFeed(Context c, AccountSession session, String projectId, boolean visible) {
        if (c == null || projectId == null) return;
        String id = projectId.trim();
        if (id.isEmpty()) return;
        Set<String> hidden = getHiddenFeedProjectIds(c, session);
        if (visible) {
            hidden.remove(id);
        } else {
            hidden.add(id);
        }
        setHiddenFeedProjectIds(c, session, hidden);
    }

    /** Clears all hidden Feed project IDs so every project becomes visible again. */
    public static void clearHiddenFeedProjects(Context c, AccountSession session) {
        setHiddenFeedProjectIds(c, session, Collections.emptySet());
    }

    /** Hides all given Feed project IDs (used by the "Clear all" toggle in project scope filter). */
    public static void hideAllFeedProjects(Context c, AccountSession session, List<SimpleFeedModel.ProjectOption> projects) {
        Set<String> all = new LinkedHashSet<>();
        if (projects != null) {
            for (SimpleFeedModel.ProjectOption opt : projects) {
                if (opt != null && opt.id != null && !opt.id.trim().isEmpty()) {
                    all.add(opt.id.trim());
                }
            }
        }
        setHiddenFeedProjectIds(c, session, all);
    }

    /** Returns {@code true} if at least one project is currently unchecked/hidden in the Feed. */
    public static boolean hasHiddenFeedProjects(Context c, AccountSession session) {
        return !getHiddenFeedProjectIds(c, session).isEmpty();
    }

    /** Device-local selected assignee keys for the Home feed (empty = all assignees). */
    public static Set<String> getSelectedFeedAssignees(Context c, AccountSession session) {
        if (c == null) return new LinkedHashSet<>();
        SharedPreferences p = prefs(c);
        String prefix = scopePrefix(session);
        String key = prefix.isEmpty() ? KEY_FEED_ASSIGNEES : (prefix + KEY_FEED_ASSIGNEES);
        Set<String> raw = p.getStringSet(key, null);
        if (raw == null && !prefix.isEmpty()) {
            raw = p.getStringSet(KEY_FEED_ASSIGNEES, null);
        }
        return raw == null ? new LinkedHashSet<>() : new LinkedHashSet<>(raw);
    }

    public static void setSelectedFeedAssignees(Context c, AccountSession session, Set<String> assignees) {
        if (c == null) return;
        Set<String> clean = new LinkedHashSet<>();
        if (assignees != null) {
            for (String s : assignees) {
                if (s != null && !s.trim().isEmpty()) clean.add(s.trim().toLowerCase(Locale.ROOT));
            }
        }
        SharedPreferences.Editor ed = prefs(c).edit();
        String prefix = scopePrefix(session);
        if (!prefix.isEmpty()) ed.putStringSet(prefix + KEY_FEED_ASSIGNEES, clean);
        ed.putStringSet(KEY_FEED_ASSIGNEES, clean);
        ed.commit();
    }

    public static void toggleFeedAssignee(Context c, AccountSession session, String assigneeKey, boolean selected) {
        if (c == null || assigneeKey == null || assigneeKey.trim().isEmpty()) return;
        String k = assigneeKey.trim().toLowerCase(Locale.ROOT);
        Set<String> cur = getSelectedFeedAssignees(c, session);
        if (selected) cur.add(k);
        else cur.remove(k);
        setSelectedFeedAssignees(c, session, cur);
    }

    public static void clearSelectedFeedAssignees(Context c, AccountSession session) {
        setSelectedFeedAssignees(c, session, Collections.emptySet());
    }

    public static boolean hasActiveFeedAssigneeFilter(Context c, AccountSession session) {
        return !getSelectedFeedAssignees(c, session).isEmpty();
    }

    public static boolean hasActiveFeedFilters(Context c, AccountSession session) {
        return hasHiddenFeedProjects(c, session) || hasActiveFeedAssigneeFilter(c, session);
    }

    /**
     * Resolves the set of visible project IDs to pass to {@link SimpleFeedModel#filterItems} from
     * the known project list and the persisted hidden (unchecked) project IDs:
     * <ul>
     *   <li>Empty result = show ALL projects (no hidden IDs, empty project list, or only stale IDs).</li>
     *   <li>Non-empty subset = show only those visible projects.</li>
     *   <li>Singleton {@link #HIDDEN_SENTINEL_NONE} = every known project was unchecked (0 items).</li>
     * </ul>
     */
    public static Set<String> resolveVisibleProjectIds(
            List<SimpleFeedModel.ProjectOption> allProjects,
            Set<String> hiddenIds) {
        if (hiddenIds == null || hiddenIds.isEmpty()
                || allProjects == null || allProjects.isEmpty()) {
            return Collections.emptySet();
        }
        Set<String> visible = new LinkedHashSet<>();
        boolean anyHiddenMatched = false;
        for (SimpleFeedModel.ProjectOption opt : allProjects) {
            if (opt == null || opt.id == null || opt.id.isEmpty()) continue;
            if (hiddenIds.contains(opt.id)) {
                anyHiddenMatched = true;
            } else {
                visible.add(opt.id);
            }
        }
        if (!anyHiddenMatched) {
            return Collections.emptySet();
        }
        if (visible.isEmpty()) {
            return Collections.singleton(HIDDEN_SENTINEL_NONE);
        }
        return visible;
    }

    /** Returns the unified experience mode: Default (native simple), Advanced (native full), or Web. */
    public static int getExperienceMode(Context c) {
        return getExperienceMode(c, resolveSession(c));
    }

    public static int getExperienceMode(Context c, AccountSession session) {
        if (c == null) return EXPERIENCE_DEFAULT;
        return resolveExperienceMode(Accounts.appMode(c), getUiMode(c, session));
    }

    /** Display label for the unified experience mode ({@code 默认 / 高级 / Web}). */
    public static String experienceModeLabel(Context c, int mode) {
        if (c == null) return "";
        if (mode == EXPERIENCE_ADVANCED) return c.getString(R.string.ui_mode_advanced);
        if (mode == EXPERIENCE_WEB) return c.getString(R.string.ui_mode_web);
        return c.getString(R.string.ui_mode_default);
    }

    /** Persists the unified experience mode without relaunching (for pre-workspace Settings). */
    public static void setExperienceMode(Context c, AccountSession session, int mode) {
        if (c == null) return;
        if (mode == EXPERIENCE_WEB) {
            Accounts.setAppMode(c, Accounts.MODE_WEB);
        } else {
            Accounts.setAppMode(c, Accounts.MODE_NATIVE);
            setSimpleMode(c, session, mode == EXPERIENCE_DEFAULT);
        }
    }

    /** Persists the unified experience mode and switches workspace cleanly. */
    public static void applyExperienceModeChange(BaseActivity a, int mode) {
        if (a == null) return;
        if (mode == EXPERIENCE_WEB) {
            Accounts.setAppMode(a, Accounts.MODE_WEB);
            a.toast(a.getString(R.string.ui_mode_switched_web));
            Intent web = WebActivity.intent(a, WebRoutes.HOME)
                    .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
            a.startActivity(web);
            a.finishAffinity();
            return;
        }
        Accounts.setAppMode(a, Accounts.MODE_NATIVE);
        applyModeChange(a, mode == EXPERIENCE_DEFAULT);
    }

    /** Modern bottom-sheet picker for the unified Default / Advanced / Web experience mode. */
    public static void showExperienceModePicker(BaseActivity a) {
        if (a == null) return;
        int current = getExperienceMode(a, a.session);
        ActionSheet.with(a)
                .title(a.getString(R.string.ui_mode_label))
                .add(ActionSheet.Item.of(
                                "default",
                                a.getString(R.string.ui_mode_default),
                                R.drawable.ic_web_smartphone,
                                0,
                                () -> {
                                    if (current != EXPERIENCE_DEFAULT) {
                                        applyExperienceModeChange(a, EXPERIENCE_DEFAULT);
                                    }
                                })
                        .withSubtitle(a.getString(R.string.ui_mode_simple_desc))
                        .withBadge(current == EXPERIENCE_DEFAULT ? "✓" : ""))
                .add(ActionSheet.Item.of(
                                "advanced",
                                a.getString(R.string.ui_mode_advanced),
                                R.drawable.ic_web_layers,
                                0,
                                () -> {
                                    if (current != EXPERIENCE_ADVANCED) {
                                        applyExperienceModeChange(a, EXPERIENCE_ADVANCED);
                                    }
                                })
                        .withSubtitle(a.getString(R.string.ui_mode_full_desc))
                        .withBadge(current == EXPERIENCE_ADVANCED ? "✓" : ""))
                .add(ActionSheet.Item.of(
                                "web",
                                a.getString(R.string.ui_mode_web),
                                R.drawable.ic_web_globe,
                                0,
                                () -> {
                                    if (current != EXPERIENCE_WEB) {
                                        applyExperienceModeChange(a, EXPERIENCE_WEB);
                                    }
                                })
                        .withSubtitle(a.getString(R.string.ui_mode_web_desc))
                        .withBadge(current == EXPERIENCE_WEB ? "✓" : ""))
                .show();
    }

    /**
     * Synchronously persists the mode switch, clears the entire task back stack so zero activities
     * from the previous mode can survive, and starts a fresh {@link ShellActivity}.
     */
    public static void applyModeChange(BaseActivity a, boolean simple) {
        if (a == null) return;
        Accounts.setAppMode(a, Accounts.MODE_NATIVE);
        setSimpleMode(a, a.session, simple);
        a.toast(a.getString(simple ? R.string.ui_mode_switched_simple : R.string.ui_mode_switched_full));
        int startTab = simple ? ShellActivity.SIMPLE_TAB_FEED : ShellActivity.TAB_HOME;
        Intent relaunch = ShellActivity.intent(a, startTab)
                .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        a.startActivity(relaunch);
        a.finishAffinity();
    }
}
