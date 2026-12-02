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
import android.widget.ScrollView;
import android.widget.TextView;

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
    private static final String EXTRA_TAB = "tab";

    private static final String EXTRA_SWITCH_PROJECT = "switch_project";
    private static final int[] EXECUTE_TABS = {R.string.nav_runs, R.string.nav_tasks,
            R.string.nav_gpu, R.string.shell_resources, R.string.web_editor};

    private final Page[] pages = new Page[5];
    private boolean pendingProjectSwitcher, pendingProjectManager;
    private int current = -1;
    private boolean resumed;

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

    static Intent projectSwitcher(Context context) {
        return intent(context, TAB_HOME).putExtra(EXTRA_SWITCH_PROJECT, true);
    }

    /** One native page within a workspace. */
    public abstract static class Page {
        protected final ShellActivity a;
        protected final SwipeRefreshLayout refresher;
        protected final LinearLayout content;
        protected boolean loaded;
        protected final ScrollView scroll;
        private int requestVersion;
        private boolean fetching;
        private int restoreScroll;
        private final Runnable ticker = this::tick;

        Page(ShellActivity activity) {
            a = activity;
            refresher = new SwipeRefreshLayout(a);
            refresher.setColorSchemeColors(Ui.accent(a));
            refresher.setProgressBackgroundColorSchemeColor(Ui.cardColor(a));
            refresher.setOnRefreshListener(() -> { ArkClient.clearReadCache(); load(true); });
            scroll = new ScrollView(a);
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
            if (fetching) return;
            fetching = true;
            int version = requestVersion;
            Async.run(a, work, result -> {
                if (version != requestVersion) return;
                fetching = false;
                done.ok(result);
            }, error -> {
                if (version != requestVersion) return;
                fetching = false;
                failed.error(error);
            });
        }

        void invalidate() {
            requestVersion++;
            fetching = false;
            loaded = false;
            restoreScroll = 0;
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

        void show() {
            if (!loaded) {
                loading();
                load(false);
            } else if (periodMs() > 0 || this instanceof HomePage) {
                load(false);
            }
            schedule();
        }

        void hide() {
            Async.main().removeCallbacks(ticker);
        }

        private void schedule() {
            Async.main().removeCallbacks(ticker);
            if (periodMs() > 0) Async.main().postDelayed(ticker, periodMs());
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
            refresher.setRefreshing(false);
        }
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        buildWorkspaceFrame(getString(R.string.nav_home), MobileWorkspaceBar.Workspace.HOME);
        pendingProjectManager = savedInstanceState == null && getIntent().getBooleanExtra("manage_projects", false);
        pendingProjectSwitcher = savedInstanceState == null && getIntent().getBooleanExtra(EXTRA_SWITCH_PROJECT, false);
        stage.removeAllViews();
        pages[TAB_HOME] = new HomePage(this);
        pages[TAB_TASKS] = new TasksPage(this);
        pages[TAB_RUNS] = new RunsPage(this);
        pages[TAB_GPU] = new GpuPage(this);
        pages[TAB_MORE] = new MorePage(this);
        for (Page page : pages) {
            page.view().setVisibility(View.GONE);
            stage.addView(page.view(), new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        updateSubtitle();
        boolean restore = savedInstanceState != null
                && session.serverUrl.equals(savedInstanceState.getString("server"))
                && session.projectId.equals(savedInstanceState.getString("project"))
                && session.user.equals(savedInstanceState.getString("user"));
        if (restore) {
            for (int i = 0; i < pages.length; i++) {
                Bundle state = savedInstanceState.getBundle("page" + i);
                if (state != null) pages[i].restoreState(state);
            }
        }
        select(restore ? savedInstanceState.getInt(EXTRA_TAB, TAB_HOME)
                : getIntent().getIntExtra(EXTRA_TAB, TAB_HOME));
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (current < 0) return;
        state.putInt(EXTRA_TAB, current);
        state.putString("server", session.serverUrl);
        state.putString("project", session.projectId);
        state.putString("user", session.user);
        for (int i = 0; i < pages.length; i++) {
            Bundle page = new Bundle();
            pages[i].saveState(page);
            state.putBundle("page" + i, page);
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        overridePendingTransition(0, 0);
        pendingProjectManager = intent.getBooleanExtra("manage_projects", false);
        pendingProjectSwitcher = intent.getBooleanExtra(EXTRA_SWITCH_PROJECT, false);
        if (ready() && intent.hasExtra(EXTRA_TAB)) select(intent.getIntExtra(EXTRA_TAB, TAB_HOME));
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ensureThemeConsistent() || !ready() || current < 0) return;
        com.masteryip.arkstudio.data.AccountSession latest =
                com.masteryip.arkstudio.platform.Accounts.active(this);
        if (latest == null) {
            toServers(null);
            return;
        }
        boolean switched = !latest.serverUrl.equals(session.serverUrl) || !latest.projectId.equals(session.projectId)
                || !latest.token.equals(session.token) || latest.isReadOnly() != session.isReadOnly();
        session = latest;
        api = com.masteryip.arkstudio.platform.Accounts.client(latest);
        updateSubtitle();
        resumed = true;
        if (switched) invalidatePages();
        pages[current].show();
        if (pendingProjectManager) {
            pendingProjectManager = false;
            manageProjects();
        } else if (pendingProjectSwitcher) {
            pendingProjectSwitcher = false;
            openProjectSwitcher();
        }
        com.masteryip.arkstudio.platform.Notifications.checkSoon(this);
    }

    @Override
    protected void onPause() {
        super.onPause();
        resumed = false;
        if (current >= 0) pages[current].hide();
    }

    void updateSubtitle() {
        updateAccountHeader();
    }

    @Override
    protected void openProjectSwitcher() {
        ((HomePage) pages[TAB_HOME]).openSwitcher();
    }

    void manageProjects() {
        ((HomePage)pages[TAB_HOME]).manageProjects();
    }

    /** After a project switch every page must refetch. */
    void invalidatePages() {
        for (Page page : pages) page.invalidate();
    }

    void sessionChanged(com.masteryip.arkstudio.data.AccountSession updated) {
        session = updated;
        api = com.masteryip.arkstudio.platform.Accounts.client(updated);
        updateSubtitle();
        invalidatePages();
        if (resumed) pages[current].show();
    }

    @Override
    boolean reopenActiveWorkspace() {
        return current == TAB_MORE;
    }

    @Override
    protected String workspaceWebRoute() {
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
        if (index < 0 || index >= pages.length) index = TAB_HOME;
        if (current >= 0) {
            pages[current].hide();
            pages[current].view().setVisibility(View.GONE);
        }
        current = index;
        MobileWorkspaceBar.Workspace workspace = index == TAB_HOME ? MobileWorkspaceBar.Workspace.HOME
                : index == TAB_MORE ? MobileWorkspaceBar.Workspace.SETTINGS : MobileWorkspaceBar.Workspace.EXECUTE;
        workspaceBar.select(workspace);
        setWorkspaceTabs(workspace == MobileWorkspaceBar.Workspace.EXECUTE ? EXECUTE_TABS : null,
                index == TAB_RUNS ? 0 : index == TAB_TASKS ? 1 : 2, this::selectExecuteTab);
        Page page = pages[index];
        page.view().setVisibility(View.VISIBLE);
        titleView.setText(workspace.label);
        if (resumed) page.show();
    }

    @Override
    protected void reload() {
        if (current >= 0) pages[current].load(true);
    }

    private final com.masteryip.arkstudio.model.BackGate backGate = new com.masteryip.arkstudio.model.BackGate();

    /** Home tab: a second back within 2.5 s goes to the server list, still signed in. */
    @Override
    public void onBackPressed() {
        if (current != TAB_HOME) {
            select(TAB_HOME);
            return;
        }
        if (backGate.press(System.currentTimeMillis())) {
            startActivity(MainActivity.serverList(this));
            finish();
        } else {
            toast(getString(R.string.back_again_servers));
        }
    }
}
