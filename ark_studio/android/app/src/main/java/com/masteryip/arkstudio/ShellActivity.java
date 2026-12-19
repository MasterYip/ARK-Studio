/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;
import com.masteryip.arkstudio.api.ArkClient;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import com.masteryip.arkstudio.model.WebRoutes;
import android.widget.LinearLayout;
import android.widget.TextView;
import androidx.activity.OnBackPressedCallback;
import androidx.core.widget.NestedScrollView;
import androidx.swiperefreshlayout.widget.SwipeRefreshLayout;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
/** Signed-in Home, Execute and Settings pages share the Web mobile workspace navigation. */
public class ShellActivity extends BaseActivity {
    public static final int TAB_HOME = 0;
    public static final int TAB_TASKS = 1;
    public static final int TAB_RUNS = 2;
    public static final int TAB_GPU = 3;
    public static final int TAB_MORE = 4;
    public static final int SIMPLE_TAB_FEED = 0;
    public static final int SIMPLE_TAB_MAP = 1;
    public static final int SIMPLE_TAB_REVIEW = SIMPLE_TAB_MAP;
    public static final int SIMPLE_TAB_SESSIONS = 2;
    public static final int SIMPLE_TAB_ME = 3;
    static final String EXTRA_TAB = "tab";
    private static final String EXTRA_SWITCH_PROJECT = "switch_project";
    private static final int[] EXECUTE_TABS = {R.string.nav_runs, R.string.nav_tasks,
            R.string.nav_gpu, R.string.shell_resources, R.string.web_editor};
    private Page[] pages = new Page[5];
    private boolean simpleMode;
    private TabletSplitController tabletSplit;
    private boolean pendingProjectSwitcher, pendingProjectManager;
    private static final long FOREGROUND_BADGE_SYNC_MS = 15_000L;
    private static final int REQ_POST_NOTIFICATIONS = 4091;
    private static final String PREF_ASKED_NOTIFY = "asked_post_notifications_v1";
    private static final long RESUME_DEFER_MS = 260L;
    private static final long STARTUP_UPDATE_DELAY_MS = 2400L;
    private int current = -1;
    private boolean resumed;
    private boolean preloadScheduled;
    private boolean startupUpdateScheduled;
    private final com.masteryip.arkstudio.update.Updater.Listener updateListener = this::syncUpdateIndicator;
    private final Runnable startupUpdateCheckTask = () -> {
        if (!resumed || isFinishing() || isDestroyed()) return;
        com.masteryip.arkstudio.update.Updater.checkIfDue(this, check -> {
            syncUpdateIndicator();
            if (!resumed || isFinishing() || isDestroyed()) return;
            if (com.masteryip.arkstudio.update.Updater.shouldShowPrompt(this, check)) {
                com.masteryip.arkstudio.update.UpdatePromptSheet.show(this, check);
            }
        });
    };
    private final Runnable prewarmMapTask = () -> {
        if (!simpleMode || isFinishing() || isDestroyed() || pages == null || pages.length <= SIMPLE_TAB_MAP) return;
        if (pages[SIMPLE_TAB_MAP] instanceof SimpleMapPage) ((SimpleMapPage) pages[SIMPLE_TAB_MAP]).prewarmSurface();
    };
    private final Runnable preloadTabsTask = () -> {
        if (!simpleMode || isFinishing() || isDestroyed() || session == null || api == null) return;
        SimpleFeedCache.preloadSimpleTabs(this, api, session, this::applyProfileAvatar);
        Async.main().postDelayed(prewarmMapTask, 1200L);
    };
    private final Runnable resumeDeferredTask = () -> {
        if (!resumed || isFinishing() || isDestroyed() || session == null || api == null) return;
        BadgeStore.get().refresh(session, api, false);
        com.masteryip.arkstudio.platform.Notifications.checkSoon(this);
    };
    private final Runnable badgeSyncTicker = new Runnable() {
        @Override
        public void run() {
            if (!resumed || isFinishing() || isDestroyed() || session == null || api == null) return;
            BadgeStore.get().refresh(session, api, false);
            Async.main().postDelayed(this, FOREGROUND_BADGE_SYNC_MS);
        }
    };
    static final int CLEAR_TAB_FLAGS =
            Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP;
    static final int WORKSPACE_TAB_FLAGS =
            Intent.FLAG_ACTIVITY_REORDER_TO_FRONT
                    | Intent.FLAG_ACTIVITY_SINGLE_TOP
                    | Intent.FLAG_ACTIVITY_NO_ANIMATION;
    public static Intent intent(Context c, int tab) {
        return new Intent(c, ShellActivity.class).putExtra(EXTRA_TAB, tab)
                .addFlags(CLEAR_TAB_FLAGS);
    }
    static Intent workspaceTab(Context context, int tab) {
        return intent(context, tab).setFlags(WORKSPACE_TAB_FLAGS);
    }
    /** One native page within a workspace. */
    public abstract static class Page {
        protected final ShellActivity a;
        protected final SwipeRefreshLayout refresher;
        protected final LinearLayout content;
        protected boolean loaded;
        protected long lastLoadedAtMs;
        protected final NestedScrollView scroll;
        private int requestVersion;
        private boolean fetching;
        private int restoreScroll;
        private final Runnable ticker = this::tick;
        Page(ShellActivity activity) {
            a = activity;
            refresher = new SwipeRefreshLayout(a);
            refresher.setColorSchemeColors(Ui.accent(a));
            refresher.setProgressBackgroundColorSchemeColor(Ui.cardColor(a));
            refresher.setOnRefreshListener(() -> {
                ArkClient.clearReadCache();
                SimpleFeedCache.markStale();
                load(true);
            });
            scroll = new NestedScrollView(a);
            scroll.setFillViewport(true);
            content = Ui.column(a);
            content.setPadding(Ui.dp(a, 14), Ui.dp(a, 6), Ui.dp(a, 14), Ui.dp(a, 24));
            scroll.addView(content, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
            refresher.addView(scroll);
        }
        View view() {
            return refresher;
        }
        abstract CharSequence title();
        /** Fetch and render; {@code user} is true for pull-to-refresh/Retry. */
        abstract void load(boolean user);
        // A project switch invalidates even a request already in the HTTP client.
        final <T> void fetch(Async.Work<T> work, Async.Done<T> done, Async.Failed failed) {
            fetch(work, done, failed, true);
        }
        final <T> void fetch(Async.Work<T> work, Async.Done<T> done, Async.Failed failed, boolean showSpinner) {
            fetch(work, done, failed, showSpinner, false);
        }
        final <T> void fetch(Async.Work<T> work, Async.Done<T> done, Async.Failed failed,
                             boolean showSpinner, boolean supersede) {
            if (fetching) {
                if (!supersede) return;
                // Explicit user pull-to-refresh supersedes any in-flight passive auto-sync so
                // the fresh request is never dropped or downgraded to preserve-order mode.
                requestVersion++;
                fetching = false;
            }
            fetching = true;
            if (showSpinner) a.setTopRefreshSpinning(true);
            int version = requestVersion;
            Async.run(a, work, result -> {
                if (version != requestVersion) return;
                fetching = false;
                done.ok(result);
            }, error -> {
                if (version != requestVersion) return;
                fetching = false;
                a.setTopRefreshSpinning(false);
                failed.error(error);
            });
        }

        void invalidate() {
            requestVersion++;
            fetching = false;
            loaded = false;
            lastLoadedAtMs = 0L;
            restoreScroll = 0;
            a.setTopRefreshSpinning(false);
            refresher.setRefreshing(false);
            content.removeAllViews();
            scroll.scrollTo(0, 0);
        }

        void saveState(Bundle state) {
            state.putInt("scroll", loaded ? scroll.getScrollY() : restoreScroll);
        }

        void restoreState(Bundle state) {
            restoreScroll = state.getInt("scroll");
        }

        /** Auto-refresh period while visible (0 = none). */
        long periodMs() {
            return 0;
        }

        /** Whether returning to or re-selecting an already-loaded page should immediately trigger a silent fetch. */
        boolean shouldReloadOnShow() {
            long p = periodMs();
            if (p > 0L) {
                if (lastLoadedAtMs <= 0L) return true;
                return (android.os.SystemClock.elapsedRealtime() - lastLoadedAtMs) >= p;
            }
            if (this instanceof HomePage) {
                if (lastLoadedAtMs <= 0L) return true;
                return (android.os.SystemClock.elapsedRealtime() - lastLoadedAtMs) >= 10_000L;
            }
            return false;
        }

        void show() {
            if (!loaded) {
                if (!fetching) {
                    loading();
                    load(false);
                }
            } else if (shouldReloadOnShow()) {
                load(false);
            }
            schedule();
        }

        void hide() {
            Async.main().removeCallbacks(ticker);
        }

        void release() {}

        private void schedule() {
            Async.main().removeCallbacks(ticker);
            long p = periodMs();
            if (p > 0L) {
                long delay = p;
                if (lastLoadedAtMs > 0L) {
                    long elapsed = android.os.SystemClock.elapsedRealtime() - lastLoadedAtMs;
                    if (elapsed < p) {
                        delay = Math.max(1500L, p - elapsed);
                    }
                }
                Async.main().postDelayed(ticker, delay);
            }
        }

        private void tick() {
            if (a.isFinishing() || a.pages[a.current] != this) return;
            load(false);
            schedule();
        }

        void loading() {
            content.removeAllViews();
            TextView text = Ui.small(a, a.getString(R.string.loading));
            text.setGravity(Gravity.CENTER);
            text.setPadding(0, Ui.dp(a, 48), 0, 0);
            content.addView(text, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        void failed(ApiException error) {
            a.setTopRefreshSpinning(false);
            refresher.setRefreshing(false);
            if (error.isSignedOut()) {
                a.signedOut();
                return;
            }
            if (loaded && !error.isUnreachable()) {
                a.toastError(error);
                return;
            }
            content.removeAllViews();
            content.addView(stateView(a, error, () -> {
                loading();
                load(true);
            }));
        }

        void rendered() {
            if (!loaded && restoreScroll > 0) {
                final int y = restoreScroll;
                final int version = requestVersion;
                scroll.post(() -> { if (version == requestVersion) scroll.scrollTo(0, y); });
                restoreScroll = 0;
            }
            loaded = true;
            lastLoadedAtMs = android.os.SystemClock.elapsedRealtime();
            a.setTopRefreshSpinning(false);
            refresher.setRefreshing(false);
        }
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        // Registered before ForceSurface.graphBack so 3D, filters, popovers and modals consume Back first.
        getOnBackPressedDispatcher().addCallback(this, new OnBackPressedCallback(true) {
            @Override public void handleOnBackPressed() { handleShellBack(); }
        });
        SimpleFeedCache.init(this);
        simpleMode = UiModeStore.isSimpleMode(this, session);
        pendingProjectManager = savedInstanceState == null && getIntent().getBooleanExtra("manage_projects", false);
        pendingProjectSwitcher = savedInstanceState == null && getIntent().getBooleanExtra(EXTRA_SWITCH_PROJECT, false);
        if (simpleMode) {
            buildSimpleWorkspaceFrame(getString(R.string.simple_nav_feed), SIMPLE_TAB_FEED,
                    this::onSimpleTabSelected, this::onSimpleQuickAddTapped, this::openSimpleQuickMenu);
            updateSimpleFilterDot(UiModeStore.hasActiveFeedFilters(this, session));
            stage.removeAllViews();
            pages = new Page[]{
                    new SimpleFeedPage(this),
                    new SimpleMapPage(this),
                    new SimpleMessagesPage(this),
                    new SimpleMePage(this)
            };
        } else {
            buildWorkspaceFrame(getString(R.string.nav_home), MobileWorkspaceBar.Workspace.HOME);
            stage.removeAllViews();
            pages = new Page[]{
                    new HomePage(this),
                    new TasksPage(this),
                    new RunsPage(this),
                    new GpuPage(this),
                    new MorePage(this)
            };
        }
        for (Page page : pages) {
            page.view().setVisibility(View.GONE);
            stage.addView(page.view(), new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        if (simpleMode) tabletSplit = TabletSplitController.attach(this, stage, savedInstanceState);
        updateSubtitle();
        boolean restore = savedInstanceState != null
                && simpleMode == savedInstanceState.getBoolean("simple_mode", false)
                && session.serverUrl.equals(savedInstanceState.getString("server"))
                && session.projectId.equals(savedInstanceState.getString("project"))
                && session.user.equals(savedInstanceState.getString("user"));
        if (restore) {
            for (int i = 0; i < pages.length; i++) {
                Bundle state = savedInstanceState.getBundle("page" + i);
                if (state != null) pages[i].restoreState(state);
            }
        }
        int rawTab = restore ? savedInstanceState.getInt(EXTRA_TAB, TAB_HOME)
                : getIntent().getIntExtra(EXTRA_TAB, TAB_HOME);
        select(UiModeStore.mapTabForMode(rawTab, simpleMode));
        if (tabletSplit != null) tabletSplit.restoreRight();
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (current < 0) return;
        state.putBoolean("simple_mode", simpleMode);
        state.putInt(EXTRA_TAB, current);
        state.putString("server", session.serverUrl);
        state.putString("project", session.projectId);
        state.putString("user", session.user);
        if (tabletSplit != null) tabletSplit.save(state);
        for (int i = 0; i < pages.length; i++) {
            Bundle page = new Bundle();
            pages[i].saveState(page);
            state.putBundle("page" + i, page);
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(MapScopeRequest.keepReturn(getIntent(), intent));
        overridePendingTransition(0, 0);
        pendingProjectManager = intent.getBooleanExtra("manage_projects", false);
        pendingProjectSwitcher = intent.getBooleanExtra(EXTRA_SWITCH_PROJECT, false);
        if (!ready()) return;
        if (UiModeStore.isSimpleMode(this, session) != simpleMode) {
            recreate();
            overridePendingTransition(0, 0);
            return;
        }
        if (intent.hasExtra(EXTRA_TAB)) {
            select(UiModeStore.mapTabForMode(intent.getIntExtra(EXTRA_TAB, TAB_HOME), simpleMode));
        }
    }

    @Override
    protected boolean deferResumeBadgeRefresh() {
        return true;
    }

    @Override
    protected void onResume() {
        final long t0 = android.os.SystemClock.elapsedRealtime();
        super.onResume();
        if (!ensureThemeConsistent() || !ready() || current < 0) return;
        com.masteryip.arkstudio.data.AccountSession latest =
                com.masteryip.arkstudio.platform.Accounts.active(this);
        if (latest == null) {
            toServers(null);
            return;
        }
        if (UiModeStore.isSimpleMode(this, latest) != simpleMode) {
            boolean nextSimple = UiModeStore.isSimpleMode(this, latest);
            Intent relaunch = ShellActivity.intent(this, nextSimple ? SIMPLE_TAB_FEED : TAB_HOME)
                    .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
            startActivity(relaunch);
            finishAffinity();
            overridePendingTransition(0, 0);
            return;
        }
        boolean serverOrAccountChanged = !latest.serverUrl.equals(session.serverUrl)
                || !latest.token.equals(session.token)
                || latest.isReadOnly() != session.isReadOnly();
        boolean projectChanged = !latest.projectId.equals(session.projectId);
        boolean switched = serverOrAccountChanged || projectChanged;
        session = latest;
        api = com.masteryip.arkstudio.platform.Accounts.client(latest);
        updateSubtitle();
        resumed = true;
        if (switched) {
            BadgeStore.get().invalidate();
            resetSimplePreload();
            if (simpleMode && !serverOrAccountChanged) {
                // In Simple Mode, Feed is cross-project; invalidate project-scoped pages
                pages[SIMPLE_TAB_MAP].invalidate();
                pages[SIMPLE_TAB_SESSIONS].invalidate();
                pages[SIMPLE_TAB_ME].invalidate();
            } else {
                invalidatePages();
            }
        }
        if (simpleMode) {
            updateSimpleFilterDot(UiModeStore.hasActiveFeedFilters(this, session));
        }
        Async.main().removeCallbacks(resumeDeferredTask);
        if (switched) {
            BadgeStore.get().refresh(session, api, true);
            com.masteryip.arkstudio.platform.Notifications.checkSoon(this);
        } else {
            // Defer non-critical background sync past the back-transition frames so animations stay 60fps.
            Async.main().postDelayed(resumeDeferredTask, RESUME_DEFER_MS);
        }
        Async.main().removeCallbacks(badgeSyncTicker);
        Async.main().postDelayed(badgeSyncTicker, FOREGROUND_BADGE_SYNC_MS);
        com.masteryip.arkstudio.update.Updater.recordVersionSeen(this);
        com.masteryip.arkstudio.update.Updater.addListener(updateListener);
        syncUpdateIndicator();
        if (!startupUpdateScheduled) {
            startupUpdateScheduled = true;
            Async.main().removeCallbacks(startupUpdateCheckTask);
            Async.main().postDelayed(startupUpdateCheckTask, STARTUP_UPDATE_DELAY_MS);
        }
        pages[current].show();
        if (simpleMode) {
            scheduleSimplePreload();
        }
        maybeRequestNotificationPermissionOnce();
        if (pendingProjectManager) {
            pendingProjectManager = false;
            manageProjects();
        } else if (pendingProjectSwitcher) {
            pendingProjectSwitcher = false;
            openProjectSwitcher();
        }
        android.util.Log.i("ARK_PERF", "shell_resume_ms="
                + (android.os.SystemClock.elapsedRealtime() - t0)
                + " tab=" + current + " switched=" + switched);
    }

    // Memoization for bottom-bar badges so repeated applyBadges() calls during onResume / tab switches cost 0.00ms.
    private org.json.JSONObject memoHomeBoardRef;
    private org.json.JSONObject memoHomeBootRef;
    private long memoHomeReadVer = -1L;
    private String memoHomeFilterKey = "";
    private com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge memoHomeBadge;

    private org.json.JSONObject memoMsgBoardRef;
    private long memoMsgReadVer = -1L;
    private String memoMsgScopeKey = "";
    private com.masteryip.arkstudio.model.UnreadBadges.SessionBadge memoMsgFallback;
    private com.masteryip.arkstudio.model.UnreadBadges.SessionBadge memoMsgBadge;

    @Override
    protected com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge resolveHomeTabBadge(
            com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge fallback) {
        if (!simpleMode) return fallback;
        SimpleFeedCache.Snapshot snap = session != null ? SimpleFeedCache.peekFast(session) : null;
        if (pages != null && pages.length > SIMPLE_TAB_FEED && pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
            com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge live =
                    ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).latestHomeBadgeFor(snap != null ? snap.board : null);
            if (live != null) return live;
        }
        if (session != null && snap != null && (snap.board != null || snap.boot != null)) {
            java.util.Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(this, session);
            java.util.Set<String> selectedAssignees = UiModeStore.getSelectedFeedAssignees(this, session);
            String feedScope = UiModeStore.getFeedScope(this, session);
            long readVer = SimpleFeedCache.localReadVersion();
            String filterKey = session.projectId + "|" + feedScope + "|" + hidden.hashCode() + ":" + hidden.size()
                    + "|" + selectedAssignees.hashCode() + ":" + selectedAssignees.size();
            if (memoHomeBadge != null
                    && snap.board == memoHomeBoardRef
                    && snap.boot == memoHomeBootRef
                    && readVer == memoHomeReadVer
                    && filterKey.equals(memoHomeFilterKey)) {
                return memoHomeBadge;
            }
            java.util.List<com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem> items =
                    SimpleFeedPage.mergeBoardAndBootstrap(snap.board, snap.boot,
                            session.projectId, session.projectName);
            java.util.List<com.masteryip.arkstudio.model.SimpleFeedModel.ProjectOption> opts =
                    snap.board != null
                            ? com.masteryip.arkstudio.model.SimpleFeedModel.extractPendingProjects(snap.board, items)
                            : com.masteryip.arkstudio.model.SimpleFeedModel.extractPendingProjects(null, items);
            java.util.Set<String> visible = UiModeStore.resolveVisibleProjectIds(opts, hidden);
            int visCount = 0;
            for (com.masteryip.arkstudio.model.SimpleFeedModel.ProjectOption opt : opts) {
                if (!hidden.contains(opt.id)) visCount++;
            }
            boolean allHidden = !opts.isEmpty() && visCount == 0;
            com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge computed =
                    com.masteryip.arkstudio.model.SimpleFeedModel.computeHomeBadge(
                            items, visible, selectedAssignees, allHidden, feedScope, session.user);
            memoHomeBoardRef = snap.board;
            memoHomeBootRef = snap.boot;
            memoHomeReadVer = readVer;
            memoHomeFilterKey = filterKey;
            memoHomeBadge = computed;
            return computed;
        }
        return fallback;
    }

    @Override
    protected com.masteryip.arkstudio.model.UnreadBadges.SessionBadge resolveMessagesTabBadge(
            com.masteryip.arkstudio.model.UnreadBadges.SessionBadge fallback) {
        if (!simpleMode || session == null) return fallback;
        SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(session);
        if (snap == null || snap.board == null) return fallback;
        boolean allProjects = UiModeStore.isAllProjectsScope(this, session);
        long readVer = SimpleFeedCache.localReadVersion();
        String scopeKey = session.projectId + "|" + (allProjects ? '1' : '0');
        if (memoMsgBadge != null
                && snap.board == memoMsgBoardRef
                && readVer == memoMsgReadVer
                && scopeKey.equals(memoMsgScopeKey)
                && java.util.Objects.equals(fallback, memoMsgFallback)) {
            return memoMsgBadge;
        }
        com.masteryip.arkstudio.model.UnreadBadges.SessionBadge computed =
                com.masteryip.arkstudio.model.SimpleFeedModel.computeMessagesBadgeFast(
                        snap.board,
                        session.projectId,
                        allProjects,
                        fallback,
                        SimpleFeedCache::isOptimisticallyReadSession);
        memoMsgBoardRef = snap.board;
        memoMsgReadVer = readVer;
        memoMsgScopeKey = scopeKey;
        memoMsgFallback = fallback;
        memoMsgBadge = computed;
        return computed;
    }

    @Override
    protected void applyBadges() {
        super.applyBadges();
        com.masteryip.arkstudio.model.UnreadBadges.AssistantBadge asst = BadgeStore.get().assistant();
        if (pages != null) {
            if (simpleMode && pages.length > SIMPLE_TAB_SESSIONS
                    && pages[SIMPLE_TAB_SESSIONS] instanceof SimpleMessagesPage) {
                ((SimpleMessagesPage) pages[SIMPLE_TAB_SESSIONS]).syncAssistantDot(asst);
            } else if (!simpleMode && pages.length > TAB_MORE
                    && pages[TAB_MORE] instanceof MorePage) {
                ((MorePage) pages[TAB_MORE]).syncAssistantDot(asst);
            }
        }
    }

    private void syncUpdateIndicator() {
        boolean hasUpdate = com.masteryip.arkstudio.update.Updater.hasPendingUpdate(this);
        if (workspaceBar != null) {
            workspaceBar.setUpdateAvailable(hasUpdate);
        }
        if (simpleMode && pages != null && pages.length > SIMPLE_TAB_ME && pages[SIMPLE_TAB_ME] instanceof SimpleMePage) {
            ((SimpleMePage) pages[SIMPLE_TAB_ME]).refreshFromScopeOrLayout();
        }
    }

    @Override
    protected void onPause() {
        super.onPause();
        resumed = false;
        com.masteryip.arkstudio.update.Updater.removeListener(updateListener);
        Async.main().removeCallbacks(resumeDeferredTask);
        Async.main().removeCallbacks(badgeSyncTicker);
        Async.main().removeCallbacks(startupUpdateCheckTask);
        if (current >= 0) pages[current].hide();
    }

    @Override
    protected void onStop() {
        super.onStop();
        int unread = currentLauncherUnread();
        com.masteryip.arkstudio.platform.LauncherBadges.syncForce(this, unread);
        BoardWidgetProvider.syncUnread(this, unread);
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, @androidx.annotation.NonNull String[] permissions,
                                           @androidx.annotation.NonNull int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode == REQ_POST_NOTIFICATIONS) {
            int unread = currentLauncherUnread();
            com.masteryip.arkstudio.platform.LauncherBadges.syncForce(this, unread);
        }
    }

    private void maybeRequestNotificationPermissionOnce() {
        if (android.os.Build.VERSION.SDK_INT < 33) return;
        if (com.masteryip.arkstudio.platform.Notifications.permitted(this)) return;
        android.content.SharedPreferences prefs = getSharedPreferences("ark_ui", MODE_PRIVATE);
        if (prefs.getBoolean(PREF_ASKED_NOTIFY, false)) return;
        prefs.edit().putBoolean(PREF_ASKED_NOTIFY, true).apply();
        requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS}, REQ_POST_NOTIFICATIONS);
    }

    private int currentLauncherUnread() {
        if (simpleMode) {
            com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge home =
                    resolveHomeTabBadge(BadgeStore.get().needs());
            com.masteryip.arkstudio.model.UnreadBadges.SessionBadge msg =
                    resolveMessagesTabBadge(BadgeStore.get().sessions());
            return (home == null ? 0 : home.unseen) + (msg == null ? 0 : msg.count);
        }
        return BadgeStore.get().launcherUnreadCount();
    }

    void syncHomeBadgesInPlace() {
        memoHomeBadge = null; memoMsgBadge = null;
        if (simpleMode && pages != null && pages.length > SIMPLE_TAB_FEED && pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
            ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).syncBadgesInPlace();
        } else applyBadges();
        int unread = currentLauncherUnread();
        com.masteryip.arkstudio.platform.LauncherBadges.syncForce(this, unread); BoardWidgetProvider.syncUnread(this, unread);
    }

    void refreshHomeFeedAfterUnreadToggle() {
        memoHomeBadge = null;
        memoMsgBadge = null;
        if (simpleMode && pages != null && pages.length > SIMPLE_TAB_FEED
                && pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
            ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).refreshAfterUnreadToggle();
        } else {
            applyBadges();
        }
        int unread = currentLauncherUnread();
        com.masteryip.arkstudio.platform.LauncherBadges.syncForce(this, unread);
        BoardWidgetProvider.syncUnread(this, unread);
    }

    @Override
    protected void onDestroy() {
        Async.main().removeCallbacks(resumeDeferredTask);
        Async.main().removeCallbacks(badgeSyncTicker);
        resetSimplePreload();
        if (tabletSplit != null) tabletSplit.release();
        if (pages != null) {
            for (Page page : pages) {
                if (page != null) page.release();
            }
        }
        super.onDestroy();
    }

    void openSimpleQuickMenu() {
        SimpleQuickMenu.show(this);
    }

    java.util.List<com.masteryip.arkstudio.model.SimpleFeedModel.ProjectOption> simpleFeedProjectOptions() {
        if (simpleMode && pages != null && pages.length > SIMPLE_TAB_FEED
                && pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
            return ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).currentProjectOptions();
        }
        return java.util.Collections.emptyList();
    }

    java.util.List<com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem> simpleFeedAllItems() {
        if (simpleMode && pages != null && pages.length > SIMPLE_TAB_FEED
                && pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
            return ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).allFeedItems();
        }
        return java.util.Collections.emptyList();
    }

    void openSimpleFeedChannel(String kind) {
        if (!simpleMode || pages == null || pages.length <= SIMPLE_TAB_FEED) return;
        String ch = com.masteryip.arkstudio.model.SimpleFeedModel.FILTER_ALL;
        if ("acceptance".equals(kind) || "review".equals(kind)) {
            ch = com.masteryip.arkstudio.model.SimpleFeedModel.FILTER_ACCEPTANCE;
        } else if ("approval".equals(kind)) {
            ch = com.masteryip.arkstudio.model.SimpleFeedModel.FILTER_APPROVAL;
        } else if ("decision".equals(kind)) {
            ch = com.masteryip.arkstudio.model.SimpleFeedModel.FILTER_DECISION;
        } else if ("assigned".equals(kind)) {
            ch = com.masteryip.arkstudio.model.SimpleFeedModel.FILTER_ASSIGNED;
        }
        if (pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
            ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).selectChannel(ch);
        }
        select(SIMPLE_TAB_FEED);
    }

    void notifySimpleScopeOrLayoutChanged() {
        updateSimpleFilterDot(UiModeStore.hasActiveFeedFilters(this, session));
        if (simpleMode && pages != null) {
            if (pages.length > SIMPLE_TAB_FEED && pages[SIMPLE_TAB_FEED] instanceof SimpleFeedPage) {
                ((SimpleFeedPage) pages[SIMPLE_TAB_FEED]).refreshFromScopeOrLayout();
            }
            if (pages.length > SIMPLE_TAB_MAP && pages[SIMPLE_TAB_MAP] instanceof SimpleMapPage) {
                ((SimpleMapPage) pages[SIMPLE_TAB_MAP]).syncFilterDot();
            }
            if (pages.length > SIMPLE_TAB_ME && pages[SIMPLE_TAB_ME] instanceof SimpleMePage) {
                ((SimpleMePage) pages[SIMPLE_TAB_ME]).refreshFromScopeOrLayout();
            }
        }
    }

    void scheduleSimplePreload() {
        if (!simpleMode || preloadScheduled || isFinishing() || isDestroyed() || session == null || api == null) {
            return;
        }
        preloadScheduled = true;
        Async.main().removeCallbacks(preloadTabsTask);
        Async.main().postDelayed(preloadTabsTask, 350L);
    }

    private void resetSimplePreload() {
        preloadScheduled = false;
        Async.main().removeCallbacks(preloadTabsTask);
        Async.main().removeCallbacks(prewarmMapTask);
    }

    void updateSubtitle() {
        updateAccountHeader();
    }

    @Override
    protected void openProjectSwitcher() {
        if (simpleMode) {
            boolean allSelected = UiModeStore.isAllProjectsScope(this, session);
            new ProjectPicker(this, project -> {
                UiModeStore.setAllProjectsScope(this, session, false);
                String pickedId = project == null ? "" : project.optString("id", "");
                if (pickedId.equals(session.projectId)) {
                    onAllProjectsScopeChanged();
                } else {
                    HomePage.switchProject(this, project, this::sessionChanged);
                }
            }).withAllProjectsOption(allSelected, () -> {
                UiModeStore.setAllProjectsScope(this, session, true);
                onAllProjectsScopeChanged();
            }).show(false);
            return;
        }
        ((HomePage) pages[TAB_HOME]).openSwitcher();
    }

    /** Refreshes Simple Mode pages after toggling between All Projects and single-project scope. */
    void onAllProjectsScopeChanged() {
        if (!simpleMode || pages == null) return;
        if (pages.length > SIMPLE_TAB_SESSIONS && pages[SIMPLE_TAB_SESSIONS] != null) pages[SIMPLE_TAB_SESSIONS].invalidate();
        if (pages.length > SIMPLE_TAB_ME && pages[SIMPLE_TAB_ME] instanceof SimpleMePage) ((SimpleMePage) pages[SIMPLE_TAB_ME]).refreshFromScopeOrLayout();
        if (resumed && current == SIMPLE_TAB_SESSIONS && pages[SIMPLE_TAB_SESSIONS] != null) pages[SIMPLE_TAB_SESSIONS].show();
        memoMsgBadge = null;
        applyBadges();
    }

    /** Prompts for a concrete target project (preserving All Projects scope) before running {@code action}. */
    void pickProjectThen(int titleRes, Runnable action) {
        new ProjectPicker(this, project -> {
            String pid = project == null ? "" : project.optString("id", "");
            if (pid.isEmpty() || pid.equals(session.projectId)) {
                if (action != null) action.run();
                return;
            }
            HomePage.switchProject(this, project, updated -> {
                sessionChanged(updated);
                if (action != null) action.run();
            });
        }).forTargetSelection(titleRes).show(false);
    }

    private void onSimpleTabSelected(int tabIndex) {
        if (tabIndex == SIMPLE_TAB_MAP && current != SIMPLE_TAB_MAP
                && UiModeStore.isAllProjectsScope(this, session)) {
            pickProjectThen(R.string.picker_choose_for_map, () -> select(SIMPLE_TAB_MAP));
            return;
        }
        select(tabIndex);
    }

    private void onSimpleQuickAddTapped() {
        if (UiModeStore.isAllProjectsScope(this, session)) {
            pickProjectThen(R.string.picker_choose_target, this::showQuickCreateSheet);
            return;
        }
        showQuickCreateSheet();
    }

    void manageProjects() {
        if (simpleMode) {
            new ProjectPicker(this, project -> HomePage.switchProject(this, project, this::sessionChanged)).show(true);
            return;
        }
        ((HomePage)pages[TAB_HOME]).manageProjects();
    }

    private void showQuickCreateSheet() {
        boolean writable = !session.isReadOnly();
        com.masteryip.arkstudio.model.UnreadBadges.AssistantBadge asstBadge = BadgeStore.get().assistant();
        int asstDotColor = asstBadge.isError() ? Ui.semErrorSolid(this)
                : (asstBadge.isUnread() ? Ui.semUnreadSolid(this) : 0);
        com.masteryip.arkstudio.ui.ActionSheet.Item assistantItem =
                com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "assistant", getString(R.string.simple_add_assistant),
                        R.drawable.ic_web_message, 1,
                        Async.start(this, new Intent(this, AssistantActivity.class)))
                        .withSubtitle(getString(R.string.simple_add_assistant_sub));
        if (asstDotColor != 0) assistantItem = assistantItem.withDot(asstDotColor);

        com.masteryip.arkstudio.ui.ActionSheet.with(this)
                .title(getString(R.string.simple_add_title))
                .subtitle(session.projectName)
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "idea", getString(R.string.simple_add_idea),
                        R.drawable.ic_web_bulb, 1,
                        () -> WorkspaceForms.create(this, "idea", Links.refreshRun(this)))
                        .withSubtitle(getString(R.string.simple_add_idea_sub))
                        .withEnabled(writable))
                .add(assistantItem)
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "task", getString(R.string.simple_add_task),
                        R.drawable.ic_pulse_tasks, 2,
                        () -> WorkspaceForms.create(this, "task", Links.refreshRun(this)))
                        .withSubtitle(getString(R.string.simple_add_task_sub))
                        .withEnabled(writable))
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "session", getString(R.string.simple_add_session),
                        R.drawable.ic_web_play, 2,
                        () -> new SessionDialogs(this).launch())
                        .withSubtitle(getString(R.string.simple_add_session_sub))
                        .withEnabled(writable))
                .show();
    }

    /** After a project switch every page must refetch. */
    void invalidatePages() {
        resetSimplePreload();
        for (Page page : pages) page.invalidate();
    }

    void sessionChanged(com.masteryip.arkstudio.data.AccountSession updated) {
        session = updated;
        api = com.masteryip.arkstudio.platform.Accounts.client(updated);
        BadgeStore.get().invalidate();
        updateSubtitle();
        if (simpleMode) {
            updateSimpleFilterDot(UiModeStore.hasActiveFeedFilters(this, session));
        }
        invalidatePages();
        BadgeStore.get().refresh(session, api, true);
        if (resumed) {
            pages[current].show();
            if (simpleMode) scheduleSimplePreload();
        }
    }

    @Override
    boolean reopenActiveWorkspace() {
        return current == TAB_MORE;
    }

    @Override
    protected String workspaceWebRoute() {
        if (simpleMode) {
            switch (current) {
                case SIMPLE_TAB_MAP: return WebRoutes.MAP;
                case SIMPLE_TAB_SESSIONS: return WebRoutes.RUNS;
                case SIMPLE_TAB_ME: return WebRoutes.SETTINGS;
                default: return WebRoutes.HOME;
            }
        }
        switch (current) {
            case TAB_TASKS: return WebRoutes.BOARD;
            case TAB_RUNS: return WebRoutes.RUNS;
            case TAB_GPU: return WebRoutes.GPU;
            case TAB_MORE: return WebRoutes.SETTINGS;
            default: return WebRoutes.HOME;
        }
    }

    private void selectExecuteTab(int index) {
        switch (index) {
            case 0: select(TAB_RUNS); break;
            case 1: select(TAB_TASKS); break;
            case 2: select(TAB_GPU); break;
            case 3: WorkspaceMenu.open(this, "#/execute/resources"); break;
            case 4: WorkspaceMenu.open(this, WebRoutes.EDITOR); break;
            default: break;
        }
    }

    void select(int index) {
        if (!ensureThemeConsistent()) return;
        index = UiModeStore.mapTabForMode(index, simpleMode);
        if (index < 0 || index >= pages.length) index = TAB_HOME;
        if (index == current && pages[index].view().getVisibility() == View.VISIBLE) {
            return;
        }
        Page prev = (current >= 0 && current < pages.length) ? pages[current] : null;
        resetServerListBackGate();
        current = index;
        if (tabletSplit != null) tabletSplit.onTabSelected(index);
        final int target = index;
        final Page page = pages[index];
        if (simpleMode) {
            workspaceBar.selectSimpleTab(index);
            setSimpleTopBarVisible(index != SIMPLE_TAB_FEED && index != SIMPLE_TAB_MAP);
            setSimpleMarkAllReadAction(index == SIMPLE_TAB_SESSIONS && page instanceof SimpleMessagesPage
                    ? ((SimpleMessagesPage) page)::markAllRead
                    : null);
            titleView.setText(page.title());
        }
        if (prev != null) {
            prev.view().setVisibility(View.GONE);
        }
        page.view().setVisibility(View.VISIBLE);
        if (!simpleMode) {
            MobileWorkspaceBar.Workspace workspace = index == TAB_HOME ? MobileWorkspaceBar.Workspace.HOME
                    : index == TAB_MORE ? MobileWorkspaceBar.Workspace.SETTINGS : MobileWorkspaceBar.Workspace.EXECUTE;
            workspaceBar.select(workspace);
            setWorkspaceTabs(workspace == MobileWorkspaceBar.Workspace.EXECUTE ? EXECUTE_TABS : null,
                    index == TAB_RUNS ? 0 : index == TAB_TASKS ? 1 : 2, this::selectExecuteTab);
            titleView.setText(workspace.label);
        }
        if (prev != null) {
            prev.hide();
        }
        if (resumed) {
            if (simpleMode) {
                // Defer page.show() by 1 frame so bottom-nav highlight, ripple & visibility switch at 0ms
                final long tapMs = android.os.SystemClock.elapsedRealtime();
                Async.main().post(() -> {
                    if (resumed && current == target && !isFinishing() && !isDestroyed()) {
                        final long showStart = android.os.SystemClock.elapsedRealtime();
                        page.show();
                        android.util.Log.i("ARK_PERF", "shell_tab_show_ms="
                                + (android.os.SystemClock.elapsedRealtime() - showStart)
                                + " total_from_tap_ms="
                                + (android.os.SystemClock.elapsedRealtime() - tapMs)
                                + " tab=" + target);
                    }
                });
            } else {
                page.show();
            }
        }
    }

    @Override
    protected void reload() {
        if (current >= 0) pages[current].load(true);
    }

    /**
     * All root tabs (Home and every other tab): a first back press or edge-swipe shows a
     * mode-aware hint; a second back within 2.5 s goes to the server list, still signed in.
     */
    private void handleShellBack() {
        if (tabletSplit != null && tabletSplit.closeOnBack()) return;
        handleBackToServerList();
    }

    /** Opens a detail/session activity in the tablet right pane; false on phones or non-split tabs. */
    boolean openRightPane(String key, Intent intent) {
        if (tabletSplit == null || current != SIMPLE_TAB_FEED && current != SIMPLE_TAB_SESSIONS) return false;
        return tabletSplit.open(key, intent);
    }
}
